// Command installskills is shared by the shell and PowerShell installers.
package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const marker = ".arturito-sha256"

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: installskills SOURCE DESTINATION")
		os.Exit(2)
	}
	for _, name := range []string{"arturito", "code-review", "sync-to-kafka", "legacy-characterize", "lang-migration"} {
		dst := filepath.Join(os.Args[2], name)
		ok, err := install(filepath.Join(os.Args[1], name), dst)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if !ok {
			fmt.Fprintf(os.Stderr, "Preserved existing or modified skill %s. Review and move it aside to install the bundled version.\n", dst)
		}
	}
}

// A directory name is not proof of ownership. Include extra files and
// directories in the digest so a local customization prevents replacement.
func digest(dir string) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(os.DirFS(dir), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == marker {
			return err
		}
		if d.IsDir() {
			fmt.Fprintf(h, "dir %q\n", path)
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unsupported skill entry %q", path)
		}
		f, err := os.Open(filepath.Join(dir, path))
		if err != nil {
			return err
		}
		defer f.Close()
		content := sha256.New()
		if _, err := io.Copy(content, f); err != nil {
			return err
		}
		fmt.Fprintf(h, "file %q %x\n", path, content.Sum(nil))
		return nil
	})
	return fmt.Sprintf("%x", h.Sum(nil)), err
}

func install(src, dst string) (bool, error) {
	info, err := os.Lstat(dst)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	if exists {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return false, nil
		}
		path := filepath.Join(dst, marker)
		m, err := os.Lstat(path)
		if err != nil || !m.Mode().IsRegular() || m.Size() != sha256.Size*2 {
			return false, nil
		}
		expected, err := os.ReadFile(path)
		if err != nil {
			return false, err
		}
		actual, err := digest(dst)
		if err != nil || actual != string(expected) {
			return false, nil
		}
	}

	stage, err := os.MkdirTemp(filepath.Dir(dst), ".arturito-install-*")
	if err != nil {
		return false, err
	}
	next, old := filepath.Join(stage, "next"), filepath.Join(stage, "old")
	defer func() {
		// If rollback failed, leave the previous copy intact for recovery.
		_ = os.RemoveAll(next)
		_ = os.Remove(stage)
	}()
	if err := os.CopyFS(next, os.DirFS(src)); err != nil {
		return false, err
	}
	sum, err := digest(next)
	if err != nil {
		return false, err
	}
	if err := os.WriteFile(filepath.Join(next, marker), []byte(sum), 0600); err != nil {
		return false, err
	}
	if exists {
		if err := os.Rename(dst, old); err != nil {
			return false, err
		}
	}
	if err := os.Rename(next, dst); err != nil {
		if exists {
			if restore := os.Rename(old, dst); restore != nil {
				return false, fmt.Errorf("install failed: %w; previous skill saved at %s: %v", err, old, restore)
			}
		}
		return false, err
	}
	return true, os.RemoveAll(old)
}
