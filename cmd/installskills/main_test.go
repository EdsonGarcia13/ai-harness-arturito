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
}
