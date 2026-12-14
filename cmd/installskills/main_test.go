package main

import (
	"os"
	"path/filepath"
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

	// Re-installing unchanged skill is a no-op, and in-place sync replaces modified
	// files and prunes deleted files cleanly even when directory rename is unavailable.
	dst2 := filepath.Join(t.TempDir(), "arturito")
	write(src, "old.txt", "drop me")
	run(dst2, true)
	run(dst2, true)
	if err := os.Remove(filepath.Join(src, "old.txt")); err != nil {
		t.Fatal(err)
	}
	write(src, "SKILL.md", "v3")
	sum, err := digest(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := syncDirInPlace(src, dst2, sum); err != nil {
		t.Fatal(err)
	}
	check(dst2, "SKILL.md", "v3")
	if _, err := os.Stat(filepath.Join(dst2, "old.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected stale file old.txt removed, err=%v", err)
	}
	run(dst2, true)
}
