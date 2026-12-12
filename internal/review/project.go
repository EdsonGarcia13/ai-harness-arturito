package review

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

//go:embed project.py
var projectEncoder string

type Project struct {
	root         *os.Root
	notes        Notes
	model, cache string
}

type profile struct {
	Vault string `json:"vault"`
	Model string `json:"model"`
	Cache bool   `json:"cache"`
}

func canonical(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// Profiles are trusted local configuration. Only the operator chooses a root.
func OpenProject(file string) (*Project, error) {
	path, err := canonical(file)
	if err != nil {
		return nil, errors.New("cannot locate project profile")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 8193))
	var cfg profile
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))))
	dec.DisallowUnknownFields()
	if err != nil || len(raw) > 8192 || dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF || strings.TrimSpace(cfg.Vault) == "" || (cfg.Model != "minilm" && cfg.Model != "e5" && cfg.Model != "gemma2") {
		return nil, errors.New("invalid profile: specify vault, model (minilm, e5 or gemma2) and optional cache")
	}
	dir := filepath.Dir(path)
	if !filepath.IsAbs(cfg.Vault) {
		cfg.Vault = filepath.Join(dir, cfg.Vault)
	}
	vault, err := canonical(cfg.Vault)
	if err != nil {
		return nil, errors.New("cannot locate project vault")
	}
	if rel, e := filepath.Rel(vault, dir); e == nil && filepath.IsLocal(rel) {
		return nil, errors.New("keep profiles outside the vault")
	}
	p := &Project{model: cfg.Model}
	scope := path + "\x00" + vault
	if cfg.Cache {
		folder := filepath.Join(dir, ".arturito-cache")
		if rel, e := filepath.Rel(folder, vault); e == nil && filepath.IsLocal(rel) {
			return nil, errors.New("vault overlaps cache directory")
		}
		if err := os.Mkdir(folder, 0700); err != nil && !os.IsExist(err) {
			return nil, err
		}
		actual, e := canonical(folder)
		if e != nil || actual != folder {
			return nil, errors.New("cache must be a local directory without redirects")
		}
		key := sha256.Sum256([]byte(scope + "\x00" + cfg.Model))
		p.cache = filepath.Join(folder, fmt.Sprintf("%x.sqlite3", key[:16]))
		if fi, e := os.Lstat(p.cache); e == nil && !fi.Mode().IsRegular() || e != nil && !os.IsNotExist(e) {
			return nil, errors.New("invalid cache file")
		}
	}
	p.root, err = os.OpenRoot(vault)
	if err != nil {
		return nil, err
	}
	p.notes = Notes{Files: p.root.FS(), scope: scope}
	return p, nil
}
func (p *Project) Close() error { return p.root.Close() }
func (p *Project) Read(in SectionInput) (Section, error) {
	out, err := p.notes.Read(in)
	if err != nil {
		return Section{}, err
	}
	if short := clip(out.Text, 600); short != out.Text {
		out.Text = short
		out.Next = in.Offset + 600
	}
	return out, nil
}

type Passage struct {
	Source    string `json:"source"`
	Heading   string `json:"heading"`
	Ref       string `json:"ref"`
	Offset    int    `json:"offset,omitempty"`
	Preview   string `json:"preview"`
	Truncated bool   `json:"truncated"`
}
type EvidencePage struct {
	Matches []Passage `json:"matches"`
	More    bool      `json:"more"`
}
type Stats struct {
	Computed int `json:"computed"`
	Windows  int `json:"windows"`
}
type ranking struct {
	Stats
	Ranked [][3]int `json:"ranked"`
	Error  string   `json:"error"`
}

func (p *Project) Ask(ctx context.Context, in SearchInput) (EvidencePage, Stats, error) {
	var result ranking
	page := EvidencePage{Matches: []Passage{}}
	if len(in.Query) > 2048 || strings.TrimSpace(in.Query) == "" {
		return page, Stats{}, errors.New("provide a query up to 2048 bytes")
	}
	if !ModelConfigured() {
		return page, Stats{}, errors.New("configure the local Python and model paths")
	}
	var parts []part
	sections := make([][3]string, 0)
	err := p.notes.walk(func(s part) {
		if s.body == "" || len(parts) > 4096 {
			return
		}
		parts = append(parts, s)
		title := strings.TrimSuffix(filepath.Base(s.source), filepath.Ext(s.source)) + " / " + s.heading
		sections = append(sections, [3]string{clip(title, 160), s.heading, s.body})
	})
	if err != nil {
		return page, Stats{}, err
	}
	if len(parts) > 4096 {
		return page, Stats{}, errors.New("select a smaller vault: maximum 4096 sections")
	}
	// Empty snapshots also evict vectors for removed sources.
	input, err := json.Marshal(map[string]any{"sections": sections, "query": in.Query, "model": p.model, "cache": p.cache})
	if err != nil {
		return page, Stats{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Getenv("ARTURITO_PYTHON"), "-I", "-B", "-c", projectEncoder, os.Getenv("ARTURITO_MODEL_DIR"))
	cmd.Stdin = bytes.NewReader(input)
	cmd.Env = append(os.Environ(), "TOKENIZERS_PARALLELISM=false")
	raw, err := cmd.Output()
	if ctx.Err() != nil {
		return page, Stats{}, ctx.Err()
	}
	if err != nil || json.Unmarshal(raw, &result) != nil {
		return page, Stats{}, errors.New("project search failed: check pinned ONNX files, Python and cache access, or use a profile with cache disabled")
	}
	switch result.Error {
	case "query":
		return page, Stats{}, errors.New("shorten the query to fit the embedding model")
	case "capacity":
		return page, Stats{}, errors.New("select a smaller vault: maximum 4096 windows")
	case "":
	default:
		return page, Stats{}, errors.New("invalid encoder result")
	}
	for _, row := range result.Ranked {
		i, start, end := row[0], row[1], row[2]
		if i < 0 || i >= len(parts) {
			return EvidencePage{}, Stats{}, errors.New("invalid section index")
		}
		part := parts[i]
		runes := []rune(part.body)
		if start < 0 || end < start || end > len(runes) {
			return EvidencePage{}, Stats{}, errors.New("invalid passage offsets")
		}
		if len(page.Matches) == 3 {
			page.More = true
			break
		}
		// Keep an exact long-tail identifier visible even inside a large model window.
		if end-start > 240 {
			window := strings.ToLower(string(runes[start:end]))
			if at := strings.Index(window, strings.ToLower(strings.TrimSpace(in.Query))); at >= 0 {
				start += max(0, len([]rune(window[:at]))-60)
			}
		}
		preview := clip(string(runes[start:end]), 240)
		hit := Passage{part.source, clip(part.heading, 90), part.ref, start, preview, start != 0 || preview != part.body}
		page.Matches = append(page.Matches, hit)
		if b, _ := json.Marshal(page); len(b) > 1600 {
			page.Matches = page.Matches[:len(page.Matches)-1]
			page.More = true
			if len(page.Matches) == 0 {
				return page, Stats{}, errors.New("source name or excerpt exceeds the output budget")
			}
			break
		}
	}
	return page, result.Stats, nil
}
