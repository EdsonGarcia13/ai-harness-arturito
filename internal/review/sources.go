package review

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Only trusted local profiles can name files. Tool arguments cannot extend this list.
type SourceCheck struct {
	Name   string `json:"name"`
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

func (p *Project) prepareChecks(dir string) error {
	if len(p.checks) > 24 {
		return errors.New("at most 24 source checks per profile")
	}
	seen := map[string]bool{}
	for i := range p.checks {
		c := &p.checks[i]
		key := strings.ToLower(strings.TrimSpace(c.Name))
		digest, err := hex.DecodeString(c.SHA256)
		if err != nil || len(digest) != sha256.Size || key == "" || len(key) > 80 || seen[key] || strings.TrimSpace(c.File) == "" {
			return errors.New("each check requires a unique name, file and SHA-256 digest")
		}
		seen[key] = true
		if !filepath.IsAbs(c.File) {
			c.File = filepath.Join(dir, c.File)
		}
	}
	return nil
}

// CheckSources only reads the explicitly pinned files, never a repository tree.
func (p *Project) CheckSources() error {
	for _, check := range p.checks {
		if !check.matches() {
			return fmt.Errorf("source %q changed or unavailable: review the source and update the affected notes and fingerprint before reuse", check.Name)
		}
	}
	return nil
}

func (c SourceCheck) matches() bool {
	const limit = 4 << 20
	info, err := os.Lstat(c.File)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return false
	}
	f, err := os.Open(c.File)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, limit+1))
	return err == nil && n <= limit && strings.EqualFold(hex.EncodeToString(h.Sum(nil)), c.SHA256)
}
