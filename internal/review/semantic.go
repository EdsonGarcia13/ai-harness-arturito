package review

import (
	"context"
	"os"
	"path/filepath"
)

// Model paths are process configuration, never supplied by tool arguments.
func ModelConfigured() bool {
	return filepath.IsAbs(os.Getenv("ARTURITO_PYTHON")) && filepath.IsAbs(os.Getenv("ARTURITO_MODEL_DIR"))
}

// Semantic shares the Gemma encoder and windowing with project queries.
// The standalone vault API has no persistent cache or lexical boosts.
func (n Notes) Semantic(in SearchInput) (EvidencePage, error) {
	out, _, err := (&Project{notes: n}).retrieve(context.Background(), in, semantic)
	return out, err
}
