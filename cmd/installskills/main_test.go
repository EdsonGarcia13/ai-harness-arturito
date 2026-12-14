package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillInstallPreservesLocalContent(t *testing.T) {
	src := t.TempDir()
	write := func(dir, name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(dir, name, want string) {
		t.Helper()
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(body) != want {
			t.Fatalf("%s: got %q, err %v", name, body, err)
		}
	}
	run := func(dst string, want bool) {
		t.Helper()
		if ok, err := install(src, dst); err != nil || ok != want {
			t.Fatalf("installed=%v, want %v, err %v", ok, want, err)
		}
	}
	custom := t.TempDir()
	write(custom, "SKILL.md", "independent")
	write(custom, "personal.txt", "mine")
	write(src, "SKILL.md", "first")
	run(custom, false)
	check(custom, "SKILL.md", "independent")
	check(custom, "personal.txt", "mine")

	dst := filepath.Join(t.TempDir(), "code-review")
	run(dst, true)
	write(src, "SKILL.md", "upgrade")
	run(dst, true)
	check(dst, "SKILL.md", "upgrade")
	if _, err := install(filepath.Join(src, "missing"), dst); err == nil {
		t.Fatal("missing source accepted")
	}
	check(dst, "SKILL.md", "upgrade")
	write(dst, "personal.txt", "keep")
	run(dst, false)
	check(dst, "personal.txt", "keep")
	if err := os.Remove(filepath.Join(dst, "personal.txt")); err != nil {
		t.Fatal(err)
	}
	write(dst, "SKILL.md", "edited")
	run(dst, false)
	check(dst, "SKILL.md", "edited")

	// Re-installing unchanged skill is a no-op, and in-place sync handles file<->dir
	// conversions, stale removals, and full rollback on failure.
	dst2 := filepath.Join(t.TempDir(), "arturito")
	write(src, "old.txt", "drop me")
	write(src, "notes", "was a file")
	run(dst2, true)
	run(dst2, true)
	if err := os.Remove(filepath.Join(src, "old.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(src, "notes")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "notes"), 0700); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(src, "notes"), "guide.md", "now a dir")
	write(src, "SKILL.md", "v3")
	sum, err := digest(src)
	if err != nil {
		t.Fatal(err)
	}
	if keep, err := syncDirInPlace(src, dst2, filepath.Join(t.TempDir(), "bak1"), sum); err != nil || keep {
		t.Fatalf("keep=%v err=%v", keep, err)
	}
	check(dst2, "SKILL.md", "v3")
	check(filepath.Join(dst2, "notes"), "guide.md", "now a dir")
	if _, err := os.Stat(filepath.Join(dst2, "old.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected stale file old.txt removed, err=%v", err)
	}
	// Directory -> file conversion.
	if err := os.RemoveAll(filepath.Join(src, "notes")); err != nil {
		t.Fatal(err)
	}
	write(src, "notes", "back to file")
	write(src, "SKILL.md", "v4")
	sum4, err := digest(src)
	if err != nil {
		t.Fatal(err)
	}
	if keep, err := syncDirInPlace(src, dst2, filepath.Join(t.TempDir(), "bak2"), sum4); err != nil || keep {
		t.Fatalf("keep=%v err=%v", keep, err)
	}
	check(dst2, "notes", "back to file")
	check(dst2, "SKILL.md", "v4")

	// Mid-sync failure must roll back dst2 to v4 (not leave half-updated files).
	write(src, "SKILL.md", "v5-broken")
	if keep, err := syncDirInPlace(src, dst2, filepath.Join(t.TempDir(), "bak3"), "0000000000000000000000000000000000000000000000000000000000000000"); err == nil || keep {
		t.Fatalf("expected clean rollback with keep=false, got keep=%v err=%v", keep, err)
	}
	check(dst2, "SKILL.md", "v4")
	check(dst2, "notes", "back to file")

	// When rollback itself fails, backup must be preserved and its path reported.
	origApply := applyDirFn
	t.Cleanup(func() { applyDirFn = origApply })
	applyDirFn = func(_, _, _ string, writeMarker bool) error {
		if writeMarker {
			return errors.New("simulated mid-update lock")
		}
		return errors.New("simulated rollback lock")
	}
	bak4 := filepath.Join(t.TempDir(), "bak4")
	keep, err := syncDirInPlace(src, dst2, bak4, sum4)
	if err == nil || !keep || !strings.Contains(err.Error(), bak4) {
		t.Fatalf("expected keep=true and backup path in error, got keep=%v err=%v", keep, err)
	}
	check(bak4, "SKILL.md", "v4")
	applyDirFn = origApply

	// Subsequent valid install must still succeed cleanly (marker wasn't corrupted).
	write(src, "SKILL.md", "v5-good")
	run(dst2, true)
	check(dst2, "SKILL.md", "v5-good")
}
