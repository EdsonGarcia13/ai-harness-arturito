// Command installskills is shared by the shell and PowerShell installers.
package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/fileutil"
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
	actual := ""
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
		actual, err = digest(dst)
		if err != nil || actual != string(expected) {
			return false, nil
		}
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return false, err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dst), ".arturito-install-*")
	if err != nil {
		return false, err
	}
	next, old, backup := filepath.Join(stage, "next"), filepath.Join(stage, "old"), filepath.Join(stage, "backup")
	keepBackup := false
	defer func() {
		// If rollback failed, leave the previous copy intact for recovery.
		_ = os.RemoveAll(next)
		if !keepBackup {
			_ = os.RemoveAll(backup)
		}
		_ = os.Remove(stage)
	}()
	if err := os.CopyFS(next, os.DirFS(src)); err != nil {
		return false, err
	}
	sum, err := digest(next)
	if err != nil {
		return false, err
	}
	// Already up-to-date: skip unnecessary directory rename (which fails on
	// Windows when an IDE file watcher holds a handle on the skill directory).
	if exists && sum == actual {
		return true, nil
	}
	if err := os.WriteFile(filepath.Join(next, marker), []byte(sum), 0600); err != nil {
		return false, err
	}
	if exists {
		if err := os.Rename(dst, old); err != nil {
			// On Windows, a running host (e.g. Antigravity plugin watcher) can hold a
			// directory handle that blocks renaming dst while allowing in-place file sync.
			preserved, syncErr := syncDirInPlace(next, dst, backup, sum)
			if syncErr == nil {
				return true, nil
			}
			keepBackup = preserved
			return false, fmt.Errorf("rename failed (%v); in-place sync failed: %w", err, syncErr)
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

var applyDirFn = applyDirInPlace

func syncDirInPlace(srcDir, dstDir, backupDir, sum string) (keepBackup bool, err error) {
	if err := os.CopyFS(backupDir, os.DirFS(dstDir)); err != nil {
		return false, err
	}
	if err := applyDirFn(srcDir, dstDir, sum, true); err != nil {
		if restoreErr := applyDirFn(backupDir, dstDir, "", false); restoreErr != nil {
			return true, fmt.Errorf("%w; rollback failed (%v); previous skill saved at %s", err, restoreErr, backupDir)
		}
		return false, err
	}
	return false, nil
}

func applyDirInPlace(srcDir, dstDir, wantSum string, writeMarker bool) error {
	wantFiles := map[string]bool{marker: true}
	wantDirs := map[string]bool{".": true}
	err := fs.WalkDir(os.DirFS(srcDir), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil || rel == "." {
			return err
		}
		if writeMarker && rel == marker {
			return nil
		}
		dstPath := filepath.Join(dstDir, filepath.FromSlash(rel))
		if d.IsDir() {
			wantDirs[rel] = true
			if st, e := os.Lstat(dstPath); e == nil && !st.IsDir() {
				if rmErr := os.Remove(dstPath); rmErr != nil {
					return rmErr
				}
			}
			return os.MkdirAll(dstPath, 0700)
		}
		wantFiles[rel] = true
		if st, e := os.Lstat(dstPath); e == nil && st.IsDir() {
			if rmErr := os.RemoveAll(dstPath); rmErr != nil {
				return rmErr
			}
		}
		data, err := os.ReadFile(filepath.Join(srcDir, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		return fileutil.Replace(dstPath, data)
	})
	if err != nil {
		return err
	}
	var staleDirs []string
	err = fs.WalkDir(os.DirFS(dstDir), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil || rel == "." || rel == marker {
			return err
		}
		if d.IsDir() {
			if !wantDirs[rel] {
				staleDirs = append(staleDirs, filepath.Join(dstDir, filepath.FromSlash(rel)))
			}
			return nil
		}
		if !wantFiles[rel] {
			return os.Remove(filepath.Join(dstDir, filepath.FromSlash(rel)))
		}
		return nil
	})
	if err != nil {
		return err
	}
	sort.Slice(staleDirs, func(i, j int) bool { return len(staleDirs[i]) > len(staleDirs[j]) })
	for _, d := range staleDirs {
		if err := os.Remove(d); err != nil {
			return err
		}
	}
	if !writeMarker {
		return nil
	}
	post, err := digest(dstDir)
	if err != nil {
		return err
	}
	if post != wantSum {
		return fmt.Errorf("in-place sync digest mismatch: got %s want %s", post, wantSum)
	}
	return fileutil.Replace(filepath.Join(dstDir, marker), []byte(wantSum))
}
