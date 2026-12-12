package review

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

//go:embed encoder.py
var encoder string

// Model paths are process configuration, never supplied by tool arguments.
func ModelConfigured() bool {
	return filepath.IsAbs(os.Getenv("ARTURITO_PYTHON")) && filepath.IsAbs(os.Getenv("ARTURITO_MODEL_DIR"))
}

func score(texts []string) ([]float64, error) {
	if !ModelConfigured() {
		return nil, errors.New("set absolute ARTURITO_PYTHON and ARTURITO_MODEL_DIR paths to enable local embeddings")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Getenv("ARTURITO_PYTHON"), "-I", "-B", "-c", encoder, os.Getenv("ARTURITO_MODEL_DIR"))
	input, err := json.Marshal(texts)
	if err != nil {
		return nil, err
	}
	cmd.Stdin = bytes.NewReader(input)
	cmd.Env = append(os.Environ(), "TOKENIZERS_PARALLELISM=false")
	raw, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errors.New("local encoder failed: check the Python runtime, tokenizer and ONNX model")
	}
	var scores []float64
	if json.Unmarshal(raw, &scores) != nil || len(scores) != len(texts)-1 {
		return nil, errors.New("invalid embedding scores")
	}
	return scores, nil
}

// Semantic searches the same bounded set of sources as Find. Every candidate
// has an independent revision reference. Similarity alone cannot prove a claim.
func (n Notes) Semantic(in SearchInput) (Hits, error) { return n.semantic(in, score) }

func (n Notes) semantic(in SearchInput, rank func([]string) ([]float64, error)) (Hits, error) {
	out := Hits{Matches: []Hit{}}
	if strings.TrimSpace(in.Query) == "" || len(in.Query) > 2048 {
		return out, errors.New("provide a query up to 2048 bytes")
	}
	texts := []string{in.Query}
	var parts []part
	if err := n.walk(func(p part) {
		if p.body == "" || len(parts) > 500 {
			return
		}
		parts = append(parts, p)
		name := strings.TrimSuffix(filepath.Base(p.source), filepath.Ext(p.source))
		texts = append(texts, clip(name+" / "+p.heading+"\n"+p.body, 2048))
	}); err != nil {
		return out, err
	}
	if len(parts) > 500 {
		return out, errors.New("more than 500 sections: select a smaller folder")
	}
	if len(parts) == 0 {
		return out, nil
	}
	values, err := rank(texts)
	if err != nil {
		return out, err
	}
	if len(values) != len(parts) {
		return out, errors.New("missing embedding scores")
	}
	order := make([]int, 0, len(parts))
	for i, value := range values {
		if value >= 0.30 {
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return values[order[i]] > values[order[j]] })
	out.More = len(order) > maxHits
	for _, idx := range order[:min(len(order), maxHits)] {
		out.Matches = append(out.Matches, parts[idx].hit())
	}
	return out, nil
}
