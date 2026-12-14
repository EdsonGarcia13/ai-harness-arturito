package review

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"unicode/utf8"
)

// Notes restricts lookups to one read-only filesystem chosen by the operator.
// Each request rescans a small folder so a long-lived server sees edits.
type Notes struct {
	Files  fs.FS
	Prefix string
	scope  string
}

func EmbeddedNotes() Notes { return Notes{Files: data, Prefix: "internal/review/"} }

const (
	maxNote     = 512 << 10
	maxTotal    = 8 << 20
	maxHits     = 5
	previewSize = 140
	pageSize    = 2000
)

type Hit struct {
	Source    string `json:"source"`
	Heading   string `json:"heading"`
	Ref       string `json:"ref"`
	Preview   string `json:"preview"`
	Truncated bool   `json:"truncated"`
}
type Hits struct {
	Matches []Hit `json:"matches"`
	More    bool  `json:"more"`
}
type SectionInput struct {
	Ref    string `json:"ref" jsonschema:"Exact revision reference from the active search tool"`
	Offset int    `json:"offset,omitempty" jsonschema:"Character offset from a search match or the previous next_offset"`
}
type Section struct {
	Source  string `json:"source"`
	Heading string `json:"heading"`
	Ref     string `json:"ref"`
	Text    string `json:"text"`
	Next    int    `json:"next_offset,omitempty"`
}
type part struct{ source, heading, ref, body string }

// Keep headings within fenced examples in their enclosing section.
func splitNote(source, text string, visit func(part)) {
	revision := sha256.Sum256([]byte(text))
	var heading, fence string
	var body strings.Builder
	index := 0
	emit := func() {
		content := strings.TrimSpace(body.String())
		body.Reset()
		if content == "" && heading == "" {
			return
		}
		key := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%x:%d", source, revision, index)))
		index++
		visit(part{source, heading, fmt.Sprintf("%x", key[:12]), content})
	}
	for line := range strings.SplitSeq(text, "\n") {
		s := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(s, fence) && strings.Trim(s, fence[:1]) == "" {
				fence = ""
			}
		} else if strings.HasPrefix(s, "```") || strings.HasPrefix(s, "~~~") {
			fence = s[:len(s)-len(strings.TrimLeft(s, s[:1]))]
		} else if title := strings.TrimLeft(s, "#"); len(s) > len(title) && len(s)-len(title) <= 6 && strings.HasPrefix(title, " ") {
			emit()
			heading = strings.TrimSpace(title)
			continue
		}
		body.WriteString(line)
		body.WriteByte('\n')
	}
	emit()
}

func (n Notes) walk(visit func(part)) error {
	_, err := n.walkWithDigest(visit)
	return err
}

func (n Notes) digest() (string, error) {
	return n.walkWithDigest(nil)
}

func (n Notes) walkWithDigest(visit func(part)) (string, error) {
	total, count := 0, 0
	var entries []string
	err := fs.WalkDir(n.Files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return errors.New("cannot scan configured notes folder")
		}
		if name == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || strings.EqualFold(d.Name(), "attachments") || strings.EqualFold(d.Name(), "adjuntos") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.EqualFold(path.Ext(name), ".md") {
			return nil
		}
		count++
		if count > 500 {
			return errors.New("more than 500 notes: select a smaller folder")
		}
		f, e := n.Files.Open(name)
		if e != nil {
			return fmt.Errorf("cannot open note %q", name)
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, maxNote+1))
		if e != nil || !utf8.Valid(b) {
			return fmt.Errorf("cannot read UTF-8 note %q", name)
		}
		total += len(b)
		if len(b) > maxNote || total > maxTotal {
			return errors.New("notes exceed 512 KiB per file or 8 MiB total")
		}
		entries = append(entries, fmt.Sprintf("%s\x00%x\n", name, sha256.Sum256(b)))
		if visit != nil {
			splitNote(n.Prefix+name, strings.TrimPrefix(strings.ReplaceAll(string(b), "\r\n", "\n"), "\ufeff"), func(p part) {
				if n.scope != "" {
					key := sha256.Sum256([]byte(n.scope + "\x00" + p.ref))
					p.ref = fmt.Sprintf("%x", key[:12])
				}
				visit(p)
			})
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(entries)
	h := sha256.New()
	for _, item := range entries {
		h.Write([]byte(item))
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func clip(s string, limit int) string {
	for i := range s {
		if limit == 0 {
			return s[:i]
		}
		limit--
	}
	return s
}

func (p part) hit() Hit {
	h, s := clip(p.heading, 100), clip(p.body, previewSize)
	return Hit{p.source, h, p.ref, s, h != p.heading || s != p.body}
}

func keywordScore(q map[string]bool, p part) int {
	return keywordScoreWithAliases(q, p, nil)
}

func keywordScoreWithAliases(q map[string]bool, p part, extra map[string]string) int {
	title := bilingualTerms(p.heading, extra, false)
	words := bilingualTerms(p.body, extra, false)
	score := 0
	for w := range q {
		if title[w] {
			score += 2
		}
		if words[w] {
			score++
		}
	}
	return score
}

func (n Notes) Find(in SearchInput) (Hits, error) {
	q := bilingualTerms(in.Query, nil, true)
	if len(q) == 0 {
		return Hits{}, errors.New("provide at least one keyword")
	}
	type candidate struct {
		hit   Hit
		score int
	}
	var top []candidate
	out := Hits{Matches: []Hit{}}
	err := n.walk(func(p part) {
		score := keywordScore(q, p)
		if score == 0 {
			return
		}
		top = append(top, candidate{p.hit(), score})
		// WalkDir supplies lexical filename order. Keep document order for ties.
		sort.SliceStable(top, func(i, j int) bool { return top[i].score > top[j].score })
		if len(top) > maxHits {
			top = top[:maxHits]
			out.More = true
		}
	})
	if err != nil {
		return Hits{}, err
	}
	for _, v := range top {
		out.Matches = append(out.Matches, v.hit)
	}
	return out, nil
}

var errUnknownRef = errors.New("unknown or stale reference: run find again")

func (n Notes) Read(in SectionInput) (Section, error) {
	if in.Offset < 0 || len(in.Ref) != 24 {
		return Section{}, errors.New("use a reference from find and a nonnegative offset")
	}
	var match part
	if err := n.walk(func(p part) {
		if p.ref == in.Ref {
			match = p
		}
	}); err != nil {
		return Section{}, err
	}
	if match.ref == "" {
		return Section{}, errUnknownRef
	}
	return sectionPage(match, in, pageSize)
}

func sectionPage(match part, in SectionInput, size int) (Section, error) {
	chars := []rune(match.body)
	if in.Offset > len(chars) {
		return Section{}, errors.New("offset exceeds section length")
	}
	end := min(len(chars), in.Offset+size)
	out := Section{Source: match.source, Heading: clip(match.heading, 100), Ref: match.ref, Text: string(chars[in.Offset:end])}
	if end < len(chars) {
		out.Next = end
	}
	return out, nil
}
