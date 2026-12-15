package review

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func put(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func openFixture(t *testing.T, dir, name, config string) *Project {
	t.Helper()
	file := filepath.Join(dir, name+".profile.json")
	put(t, file, config)
	p, err := OpenProject(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	return p
}

func TestProfileScope(t *testing.T) {
	root := t.TempDir()
	for _, v := range []string{"a", "b"} {
		if err := os.Mkdir(filepath.Join(root, v), 0700); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(root, v, "note.md"), "# Pilot\n"+strings.Repeat("ñ", 605))
	}
	a := openFixture(t, root, "one", `{"vault":"a","model":"gemma2","cache":true}`)
	b := openFixture(t, root, "two", `{"vault":"b","model":"gemma2","cache":true}`)
	c := openFixture(t, root, "off", `{"vault":"a","model":"gemma2"}`)
	if a.cache == b.cache || c.cache != "" {
		t.Fatal("cache scope")
	}
	hits, err := a.notes.Find(SearchInput{"Pilot"})
	if err != nil || len(hits.Matches) != 1 {
		t.Fatal(err, hits)
	}
	ref := hits.Matches[0].Ref
	s, err := a.Read(SectionInput{Ref: ref})
	if err != nil || s.Next != 600 || s.Text != strings.Repeat("ñ", 600) {
		t.Fatal(s, err)
	}
	for _, other := range []*Project{b, c} {
		if _, err := other.Read(SectionInput{Ref: ref}); err == nil {
			t.Fatal("cross-profile reference")
		}
	}
	for _, bad := range []string{`{}`, `{"vault":"a","model":"xx"}`, `{"vault":"a","model":"gemma2","other":true}`, `{"vault":".","model":"gemma2"}`, `{"vault":"a","model":"gemma2"}{}`} {
		path := filepath.Join(root, "bad.json")
		put(t, path, bad)
		if p, err := OpenProject(path); err == nil {
			p.Close()
			t.Fatal("accepted", bad)
		}
	}
}

func TestOptionalProjectIndex(t *testing.T) {
	if !ModelConfigured() {
		t.Skip("optional local model required")
	}
	dir := t.TempDir()
	vault := filepath.Join(dir, "notes")
	if err := os.Mkdir(vault, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(vault, "migration.md")
	text := "# Notes\n" + strings.Repeat("La proyección avanza por etapas. ", 100) + "TAIL_MARKER_781 se debe verificar.\n# Other\n"
	put(t, path, text+"Primera versión")
	p := openFixture(t, dir, "pilot", `{"vault":"notes","model":"gemma2","cache":true}`)
	ask := func() (EvidencePage, Stats) {
		t.Helper()
		page, s, err := p.Ask(t.Context(), ProjectQuery{Query: "TAIL_MARKER_781"})
		if err != nil {
			t.Fatal(err)
		}
		return page, s
	}
	cold, s := ask()
	if s.Computed < 2 || len(cold.Matches) < 1 || !strings.Contains(cold.Matches[0].Preview, "TAIL_MARKER_781") || cold.Matches[0].Offset == 0 {
		t.Fatal(cold, s)
	}
	hit := cold.Matches[0]
	section, err := p.Read(SectionInput{Ref: hit.Ref, Offset: hit.Offset})
	if err != nil || !strings.HasPrefix(section.Text, hit.Preview) {
		t.Fatal(section, err)
	}
	warm, s := ask()
	if s.Computed != 0 || !reflect.DeepEqual(warm, cold) {
		t.Fatal(warm, s)
	}
	raw, _ := json.Marshal(warm)
	if len(raw) > 1600 {
		t.Fatal("budget exceeded")
	}
	b, err := os.ReadFile(p.cache)
	if err != nil || bytes.Contains(b, []byte("TAIL_MARKER_781")) {
		t.Fatal("cache contents", err)
	}
	put(t, path, text+"Segunda versión")
	if _, err := p.Read(SectionInput{Ref: hit.Ref}); err == nil {
		t.Fatal("stale")
	}
	if s, err := p.Index(t.Context()); err != nil || s.Computed != 1 {
		t.Fatal(s, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if page, s := ask(); len(page.Matches) != 0 || s.Windows != 0 {
		t.Fatal(page, s)
	}
	count, err := exec.Command(os.Getenv("ARTURITO_PYTHON"), "-I", "-B", "-c", "import sqlite3,sys;print(sqlite3.connect(sys.argv[1]).execute('select count(*) from vectors').fetchone()[0])", p.cache).Output()
	if err != nil || strings.TrimSpace(string(count)) != "0" {
		t.Fatal("orphan vectors", err)
	}
}

func TestOptionalGemmaNoDiskCache(t *testing.T) {
	if !ModelConfigured() {
		t.Skip("optional local encoder required")
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("ARTURITO_MODEL_DIR"), "gemma2", "tokenizer.json")); os.IsNotExist(err) {
		t.Skip("optional Gemma model required")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "vault"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "vault", "decisions.md"), "# Data migration\n"+strings.Repeat("Revisión del piloto de migración. ", 220)+"FROZEN_ORDER_9173 requiere verificación manual.")
	p := openFixture(t, dir, "test", `{"vault":"vault","model":"gemma2","cache":false}`)
	result, stats, err := p.Ask(t.Context(), ProjectQuery{Query: "FROZEN_ORDER_9173"})
	if err != nil || stats.Windows < 2 || len(result.Matches) != 1 || !strings.Contains(result.Matches[0].Preview, "FROZEN_ORDER_9173") {
		t.Fatal(result, stats, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".arturito-cache")); !os.IsNotExist(err) {
		t.Fatal("cache unexpectedly created")
	}
}

func TestOptionalGemmaProject(t *testing.T) {
	if !ModelConfigured() {
		t.Skip("optional local encoder required")
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("ARTURITO_MODEL_DIR"), "gemma2", "tokenizer.json")); os.IsNotExist(err) {
		t.Skip("optional EmbeddingGemma 2 model required")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "docs", "checkout.md"), "# Propiedad de datos\nEl monolito es el único escritor de pedidos.\n# Calendario\nEl lunes hay reunión.")
	p := openFixture(t, dir, "pilot", `{"vault":"docs","model":"gemma2","cache":true}`)
	query := ProjectQuery{Query: "Who writes orders?"}
	first, s, err := p.Ask(t.Context(), query)
	if err != nil || s.Computed != 2 || len(first.Matches) == 0 || first.Matches[0].Heading != "Propiedad de datos" {
		t.Fatal(first, s, err)
	}
	next, s, err := p.Ask(t.Context(), query)
	if err != nil || s.Computed != 0 || !reflect.DeepEqual(first, next) {
		t.Fatal(next, s, err)
	}
}

func TestOptionalGemmaRestoresConcurrentlyEvictedVectors(t *testing.T) {
	if !ModelConfigured() {
		t.Skip("optional local encoder required")
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("ARTURITO_MODEL_DIR"), "gemma2", "tokenizer.json")); os.IsNotExist(err) {
		t.Skip("optional EmbeddingGemma 2 model required")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "docs", "notes.md"), "# Alpha\nFirst invariant.\n# Beta\nSecond invariant.")
	p := openFixture(t, dir, "pilot", `{"vault":"docs","model":"gemma2","cache":true}`)
	if s, err := p.Index(t.Context()); err != nil || s.Windows != 2 || s.Computed != 2 {
		t.Fatalf("initial index: %+v err=%v", s, err)
	}

	// Deterministically reproduce concurrent eviction: delete one vector from
	// SQLite after search() reads cached vectors and before BEGIN IMMEDIATE.
	harnessPy := `
import importlib.util, io, json, sqlite3, sys
from pathlib import Path
src = Path(sys.argv[2]).read_text(encoding="utf-8")
code, _, _ = src.partition("\nrequest = json.load(")
ns = {}
exec(compile(code, sys.argv[2], "exec"), ns)
orig_windows = ns["Encoder"].windows
evicted = False
db_path = sys.argv[3]
def hooked_windows(self, title, body):
    global evicted
    if not evicted:
        evicted = True
        other = sqlite3.connect(db_path, timeout=20, isolation_level=None)
        other.execute("BEGIN IMMEDIATE")
        key = other.execute("SELECT key FROM vectors LIMIT 1").fetchone()[0]
        other.execute("DELETE FROM vectors WHERE key=?", (key,))
        other.execute("COMMIT")
        other.close()
    return orig_windows(self, title, body)
ns["Encoder"].windows = hooked_windows
db = sqlite3.connect(db_path, timeout=20, isolation_level=None)
res = ns["search"]({
    "sections": [["notes / Alpha", "Alpha", "First invariant."], ["notes / Beta", "Beta", "Second invariant."]],
    "query": "",
    "index_only": True,
    "cache": db_path,
}, db)
count = db.execute("SELECT count(*) FROM vectors").fetchone()[0]
db.close()
print(json.dumps({"res": res, "count": count}))
`
	out, err := exec.Command(os.Getenv("ARTURITO_PYTHON"), "-I", "-B", "-c", harnessPy, os.Getenv("ARTURITO_MODEL_DIR"), "project.py", p.cache).CombinedOutput()
	if err != nil {
		t.Fatalf("concurrent eviction harness failed: %v\n%s", err, string(out))
	}
	var got struct {
		Res   struct{ Computed, Windows int } `json:"res"`
		Count int                             `json:"count"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("invalid output %q: %v", string(out), err)
	}
	if got.Res.Windows != 2 || got.Count != 2 {
		t.Fatalf("expected concurrently evicted vector restored (windows=2, count=2), got %+v", got)
	}
	// Repeating Index() must compute 0 vectors because all 2 remain cached.
	if s, err := p.Index(t.Context()); err != nil || s.Windows != 2 || s.Computed != 0 {
		t.Fatalf("expected 0 recomputations after restore, got %+v err=%v", s, err)
	}
}

func pythonWithSQLite(t *testing.T) string {
	t.Helper()
	py := strings.TrimSpace(os.Getenv("ARTURITO_PYTHON"))
	if py == "" {
		for _, cand := range []string{"python3", "python"} {
			if found, err := exec.LookPath(cand); err == nil {
				if exec.Command(found, "-c", "import sqlite3").Run() == nil {
					py = found
					break
				}
			}
		}
	}
	if py == "" {
		t.Skip("python with stdlib sqlite3 required")
	}
	return py
}

func TestEmptyRepoSendsCacheGeneration(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"notes", "repo"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("ARTURITO_PYTHON", pythonWithSQLite(t))
	t.Setenv("ARTURITO_MODEL_DIR", dir)
	p := openFixture(t, dir, "pilot", `{"vault":"notes","model":"gemma2","cache":true,"repos":[{"name":"orders","path":"repo","extract":true}]}`)

	// Check the actual request sent by Go even when there are no observed
	// files. Simulate a peer publishing between the scan and encoder startup.
	original := projectEncoder
	t.Cleanup(func() { projectEncoder = original })
	projectEncoder = `
import json, sqlite3, sys
req = json.load(sys.stdin.buffer)
db = sqlite3.connect(req["cache"])
before = db.execute("PRAGMA user_version").fetchone()[0]
db.execute("PRAGMA user_version = 7")
db.close()
assert req["snapshot_gen"] == before
print('{"windows":0,"computed":0,"ranked":[]}')
`
	for _, want := range []int{0, 7} {
		got, err := readCacheGeneration(t.Context(), p.cache)
		if err != nil || got != want {
			t.Fatalf("generation = %d, want %d, err=%v", got, want, err)
		}
		if _, err := p.Index(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := readCacheGeneration(ctx, p.cache); err != context.Canceled {
		t.Fatalf("canceled generation read returned %v", err)
	}
}

// TestProjectPyConcurrencyAndVaultFreshnessWithoutGemma exercises the real
// project.py transaction, concurrent eviction restore, and vault_changed guard
// in CI without requiring Gemma ONNX weights or third-party Python packages.
func TestProjectPyConcurrencyAndVaultFreshnessWithoutGemma(t *testing.T) {
	py := pythonWithSQLite(t)

	dir := t.TempDir()
	vault := filepath.Join(dir, "vault")
	for _, d := range []string{
		filepath.Join(vault, "a"),
		filepath.Join(vault, "a-b"),
		filepath.Join(vault, "attachments"),
		filepath.Join(vault, "adjuntos"),
	} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	notePath := filepath.Join(vault, "a", "retry.md")
	put(t, notePath, "# Retry Policy\nAllow five retries.\n")
	put(t, filepath.Join(vault, "a-b", "other.md"), "# Other\nSecondary note.\n")
	put(t, filepath.Join(vault, ".hidden.md"), "# Secret\nIgnored.\n")
	put(t, filepath.Join(vault, "attachments", "ignore.md"), "# Ignored\nAttachment.\n")
	put(t, filepath.Join(vault, "adjuntos", "ignorado.md"), "# Ignorado\nAdjunto.\n")
	// On Windows, verify real NTFS directory junctions are skipped identically by Go and Python.
	if runtime.GOOS == "windows" {
		outside := t.TempDir()
		put(t, filepath.Join(outside, "escaped.md"), "# Escaped\nMust not be digested.\n")
		junction := filepath.Join(vault, "linked-junction")
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", junction, outside).CombinedOutput(); err != nil {
			t.Fatalf("mklink /J failed: %v\n%s", err, string(out))
		}
		t.Cleanup(func() { _ = os.Remove(junction) })
	}

	p := openFixture(t, dir, "ci", `{"vault":"vault","model":"none"}`)
	goDigest, err := p.notes.digest()
	if err != nil || len(goDigest) != 64 {
		t.Fatalf("unexpected Go vault digest: %q err=%v", goDigest, err)
	}

	pkgPath := filepath.Join(dir, "package.json")
	put(t, pkgPath, `{"dependencies":{"kafkajs":"1.0.0"}}`)
	dbPath := filepath.Join(dir, "cache.sqlite")
	script := `
import hashlib, json, math, sqlite3, struct, sys, types
from pathlib import Path

# Lightweight stdlib-only stubs for numpy/onnxruntime/tokenizers so CI runs
# the real project.py search() and vault_digest() without Gemma weights.
class FakeVec(list):
    def __matmul__(self, other):
        return sum(a * b for a, b in zip(self, other))
    def astype(self, _dtype):
        return self
    def tobytes(self):
        return struct.pack("<768f", *self)

class FakeArr:
    def __init__(self, vals):
        self.vals = vals
    def tobytes(self):
        return struct.pack(f"<{len(self.vals)}i", *self.vals)

np_mod = types.ModuleType("numpy")
np_mod.int64 = int
np_mod.float32 = float
np_mod.asarray = lambda vals, dtype=None: FakeArr(vals)
np_mod.frombuffer = lambda b, dtype=None: FakeVec(struct.unpack("<768f", b))
np_mod.linalg = types.SimpleNamespace(norm=lambda v: math.sqrt(sum(x * x for x in v)))
sys.modules["numpy"] = np_mod
sys.modules["onnxruntime"] = types.ModuleType("onnxruntime")
sys.modules["tokenizers"] = types.ModuleType("tokenizers")

src = Path(sys.argv[2]).read_text(encoding="utf-8")
code, _, _ = src.partition("\nrequest = json.load(")
ns = {}
exec(compile(code, sys.argv[2], "exec"), ns)

vault_dir = sys.argv[3]
go_digest = sys.argv[4]
db_path = sys.argv[5]
note_path = Path(sys.argv[6])

py_digest = ns["vault_digest"](vault_dir)
assert py_digest == go_digest, f"vault digest mismatch: py={py_digest} go={go_digest}"

class StubEncoder:
    limit = 512
    floor = 0.60
    query_prefix = "q: "
    salt = b"stub-salt"
    hook = None
    def __init__(self):
        self.tok = types.SimpleNamespace(encode=lambda s: types.SimpleNamespace(ids=[ord(c) for c in s[:32]]))
    def windows(self, title, body):
        if StubEncoder.hook:
            h = StubEncoder.hook
            StubEncoder.hook = None
            h()
        toks = [ord(c) for c in (title + "|" + body)[:64]]
        yield 0, len(body), toks
    def vector(self, tokens):
        h = hashlib.sha256(bytes(t % 256 for t in tokens)).digest()
        vals = [((h[i % len(h)] / 255.0) - 0.5) for i in range(768)]
        n = math.sqrt(sum(x * x for x in vals))
        return FakeVec([x / n for x in vals])

ns["Encoder"] = StubEncoder
db = sqlite3.connect(db_path, timeout=20, isolation_level=None)

v1_sections = [["retry / Retry Policy", "Retry Policy", "Allow five retries."], ["other / Other", "Other", "Secondary note."]]
# 1) Initial index of v1 (2 vectors).
r1 = ns["search"]({"sections": v1_sections, "query": "", "index_only": True, "vault_dir": vault_dir, "vault_digest": py_digest}, db)
assert r1["windows"] == 2 and r1["computed"] == 2, r1
assert db.execute("SELECT count(*) FROM vectors").fetchone()[0] == 2

# 2) Concurrent eviction restore: another connection deletes 1 vector after initial SELECT.
def evict_one():
    other = sqlite3.connect(db_path, timeout=20, isolation_level=None)
    other.execute("BEGIN IMMEDIATE")
    k = other.execute("SELECT key FROM vectors LIMIT 1").fetchone()[0]
    other.execute("DELETE FROM vectors WHERE key=?", (k,))
    other.execute("COMMIT")
    other.close()

StubEncoder.hook = evict_one
r2 = ns["search"]({"sections": v1_sections, "query": "", "index_only": True, "vault_dir": vault_dir, "vault_digest": py_digest}, db)
assert r2["windows"] == 2 and r2["computed"] == 0, r2
assert db.execute("SELECT count(*) FROM vectors").fetchone()[0] == 2, "evicted vector was not restored"

# 3) Concurrent vault edit: while slow query runs on v1, vault changes to v2 and host B indexes v2.
#    Slow v1 query must abort with vault_changed and MUST NOT restore v1 vectors or delete v2 vectors.
v2_keys = []
def edit_and_index_v2():
    note_path.write_text("# Retry Policy\nAllow two retries.\n", encoding="utf-8")
    v2_digest = ns["vault_digest"](vault_dir)
    other = sqlite3.connect(db_path, timeout=20, isolation_level=None)
    v2_sections = [["retry / Retry Policy", "Retry Policy", "Allow two retries."], ["other / Other", "Other", "Secondary note."]]
    rb = ns["search"]({"sections": v2_sections, "query": "", "index_only": True, "vault_dir": vault_dir, "vault_digest": v2_digest}, other)
    assert rb["windows"] == 2 and rb["computed"] == 1, rb
    v2_keys.extend(sorted(row[0] for row in other.execute("SELECT key FROM vectors")))
    other.close()

StubEncoder.hook = edit_and_index_v2
r3 = ns["search"]({"sections": v1_sections, "query": "retries", "vault_dir": vault_dir, "vault_digest": py_digest}, db)
assert r3 == {"error": "vault_changed"}, f"expected vault_changed, got {r3}"
after_keys = sorted(row[0] for row in db.execute("SELECT key FROM vectors"))
assert after_keys == v2_keys, "stale v1 run overwrote v2 cache vectors!"

# 4) Concurrent observed repo file edit (e.g. package.json): while slow run uses v1 package.json,
#    package.json changes to v2 and host B indexes v2. Slow run must abort with observed_changed
#    and MUST NOT restore v1 package.json vectors.
pkg_path = Path(sys.argv[7])
pkg_v1_digest = hashlib.sha256(pkg_path.read_bytes()).hexdigest()
cur_v_digest = ns["vault_digest"](vault_dir)
pkg_v1_sections = [["repo://app/package.json / Observed dependencies in app", "Observed dependencies in app", "kafkajs@1.0.0"]]
r_pkg1 = ns["search"]({
    "sections": pkg_v1_sections, "query": "", "index_only": True,
    "vault_dir": vault_dir, "vault_digest": cur_v_digest,
    "observed_files": [[str(pkg_path), pkg_v1_digest]],
}, db)
assert r_pkg1["windows"] == 1 and r_pkg1["computed"] == 1, r_pkg1

pkg_v2_keys = []
def edit_pkg_v2():
    pkg_path.write_text('{"dependencies":{"kafkajs":"2.0.0"}}', encoding="utf-8")
    pkg_v2_digest = hashlib.sha256(pkg_path.read_bytes()).hexdigest()
    other = sqlite3.connect(db_path, timeout=20, isolation_level=None)
    pkg_v2_sections = [["repo://app/package.json / Observed dependencies in app", "Observed dependencies in app", "kafkajs@2.0.0"]]
    rb = ns["search"]({
        "sections": pkg_v2_sections, "query": "", "index_only": True,
        "vault_dir": vault_dir, "vault_digest": cur_v_digest,
        "observed_files": [[str(pkg_path), pkg_v2_digest]],
    }, other)
    assert rb["windows"] == 1 and rb["computed"] == 1, rb
    pkg_v2_keys.extend(sorted(row[0] for row in other.execute("SELECT key FROM vectors")))
    other.close()

StubEncoder.hook = edit_pkg_v2
r_pkg_stale = ns["search"]({
    "sections": pkg_v1_sections, "query": "kafkajs",
    "vault_dir": vault_dir, "vault_digest": cur_v_digest,
    "observed_files": [[str(pkg_path), pkg_v1_digest]],
}, db)
assert r_pkg_stale == {"error": "observed_changed"}, f"expected observed_changed, got {r_pkg_stale}"
after_pkg_keys = sorted(row[0] for row in db.execute("SELECT key FROM vectors"))
assert after_pkg_keys == pkg_v2_keys, "stale package.json run overwrote v2 cache vectors!"

# 5) Concurrent NEW manifest added while Host A runs with observed_files=[]:
#    Host B indexes the brand-new manifest (bumping PRAGMA user_version); when Host A
#    commits, cur_gen != cache_gen so Host A MUST NOT delete Host B's freshly indexed vector.
v2_base = [["retry / Retry Policy", "Retry Policy", "Allow two retries."]]
r_base = ns["search"]({
    "sections": v2_base, "query": "", "index_only": True,
    "vault_dir": vault_dir, "vault_digest": cur_v_digest,
}, db)
assert r_base["windows"] == 1 and db.execute("SELECT count(*) FROM vectors").fetchone()[0] == 1
snapshot_gen = db.execute("PRAGMA user_version").fetchone()[0]

new_manifest_key = []
def add_brand_new_manifest():
    other = sqlite3.connect(db_path, timeout=20, isolation_level=None)
    rb = ns["search"]({
        "sections": v2_base + [["repo://app/go.mod / Observed dependencies in app", "Observed dependencies in app", "mod@v1.0.0"]],
        "query": "", "index_only": True,
        "vault_dir": vault_dir, "vault_digest": cur_v_digest,
    }, other)
    assert rb["windows"] == 2 and rb["computed"] == 1, rb
    new_manifest_key.extend(sorted(row[0] for row in other.execute("SELECT key FROM vectors")))
    other.close()

StubEncoder.hook = add_brand_new_manifest
r_old_no_manifest = ns["search"]({
    "sections": v2_base, "query": "retries",
    "vault_dir": vault_dir, "vault_digest": cur_v_digest,
}, db)
assert "error" not in r_old_no_manifest, r_old_no_manifest
kept_keys = sorted(row[0] for row in db.execute("SELECT key FROM vectors"))
assert kept_keys == new_manifest_key and len(kept_keys) == 2, f"older run pruned newly added manifest vector: {len(kept_keys)}"

# 6) Go had already scanned the empty repo when B committed, but Python
# starts afterwards. Its first SQLite read sees B's generation, not A's.
stale_request = {"sections": v2_base, "query": "", "index_only": True,
                 "snapshot_gen": snapshot_gen}
latest_gen = db.execute("PRAGMA user_version").fetchone()[0]
assert latest_gen != snapshot_gen
ns["search"](stale_request, db)
assert sorted(row[0] for row in db.execute("SELECT key FROM vectors")) == new_manifest_key, "late reader pruned a newer snapshot"
assert db.execute("PRAGMA user_version").fetchone()[0] == latest_gen

# A fresh snapshot with the same inputs represents a real removal. It must
# still be able to prune the old dependency without recomputing the note.
fresh = ns["search"]({**stale_request, "snapshot_gen": latest_gen}, db)
assert fresh["computed"] == 0 and db.execute("SELECT count(*) FROM vectors").fetchone()[0] == 1

db.close()
print("CI_PYTHON_CONCURRENCY_OK")
`
	out, err := exec.Command(py, "-I", "-B", "-c", script, dir, "project.py", vault, goDigest, dbPath, notePath, pkgPath).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "CI_PYTHON_CONCURRENCY_OK") {
		t.Fatalf("project.py CI concurrency test failed: err=%v\n%s", err, string(out))
	}
}

type mutatingFS struct {
	base    fs.FS
	trigger string
	onOpen  func()
	fired   bool
}

func (m *mutatingFS) Open(name string) (fs.File, error) {
	if !m.fired && name == m.trigger {
		m.fired = true
		m.onOpen()
	}
	return m.base.Open(name)
}

func (m *mutatingFS) ReadDir(name string) ([]fs.DirEntry, error) {
	return fs.ReadDir(m.base, name)
}

func TestExactLookupRejectsVaultChangedMidRead(t *testing.T) {
	dir := t.TempDir()
	vault := filepath.Join(dir, "vault")
	if err := os.MkdirAll(vault, 0700); err != nil {
		t.Fatal(err)
	}
	aPath := filepath.Join(vault, "a.md")
	put(t, aPath, "# OrderPlaced.v1\nAllow five retries.\n")
	put(t, filepath.Join(vault, "b.md"), "# Other\nUnrelated.\n")

	p := openFixture(t, dir, "exact", `{"vault":"vault","model":"none"}`)
	// Mutate a.md right after it has been read (when b.md is opened during the same walk).
	p.notes.Files = &mutatingFS{
		base:    p.notes.Files,
		trigger: "b.md",
		onOpen: func() {
			put(t, aPath, "# OrderPlaced.v1\nAllow two retries.\n")
		},
	}

	if page, _, err := p.Ask(t.Context(), ProjectQuery{Query: "OrderPlaced.v1", Exact: true}); err == nil || !strings.Contains(err.Error(), "vault notes changed") {
		t.Fatalf("expected stale exact lookup rejected, got page=%+v err=%v", page, err)
	}
	// Retry must succeed with the fresh "two retries" rule.
	page, stats, err := p.Ask(t.Context(), ProjectQuery{Query: "OrderPlaced.v1", Exact: true})
	if err != nil || !stats.Exact || len(page.Matches) != 1 || !strings.Contains(page.Matches[0].Preview, "two retries") {
		t.Fatalf("expected fresh retry result, got page=%+v stats=%+v err=%v", page, stats, err)
	}
}
