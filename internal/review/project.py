"""One offline request. Only model-specific digests and document vectors persist."""
import hashlib
import json
import math
import os
import re
import sqlite3
import sys
from pathlib import Path

base = Path(sys.argv[1])
sys.path.insert(0, str(base / "packages"))
import numpy as np
import onnxruntime as ort
import tokenizers

STOP = set("""a al ante con como cómo de del el en es esta este la las lo los me mi o para por que qué se si sin su un una y
a an and are at can do does for from how i in is it my of on or our should the to what when where which with would""".split())


def terms(text):
    return set(re.findall(r"[^\W_]+", text.casefold())) - STOP


def verified(path, expected):
    with path.open("rb") as stream:
        if hashlib.file_digest(stream, "sha256").hexdigest() != expected:
            raise ValueError("model mismatch")
    return str(path)


def is_reparse_or_link(child):
    if child.is_symlink():
        return True
    if hasattr(child, "is_junction") and child.is_junction():
        return True
    try:
        st = os.lstat(child)
        if getattr(st, "st_reparse_tag", 0) != 0:
            return True
    except OSError:
        return True
    return False


def vault_digest(vault_dir):
    root = Path(vault_dir)
    if not root.is_dir():
        raise OSError("vault unavailable")
    entries = []
    total = 0

    def walk(cur, prefix):
        nonlocal total
        for child in cur.iterdir():
            name = child.name
            low = name.lower()
            if name.startswith(".") or low in ("attachments", "adjuntos") or is_reparse_or_link(child):
                continue
            rel = f"{prefix}/{name}" if prefix else name
            if child.is_dir():
                walk(child, rel)
            elif child.is_file() and low.endswith(".md"):
                if len(entries) >= 500:
                    raise OSError("vault limit")
                data = child.read_bytes()
                total += len(data)
                if len(data) > 512 * 1024 or total > 8 * 1024 * 1024:
                    raise OSError("vault limit")
                entries.append(f"{rel}\x00{hashlib.sha256(data).hexdigest()}\n")

    walk(root, "")
    entries.sort()
    h = hashlib.sha256()
    for item in entries:
        h.update(item.encode("utf-8"))
    return h.hexdigest()


class Encoder:
    limit = 512
    floor = 0.60
    query_prefix = "task: search result | query: "

    def __init__(self):
        weights = "d06edd601f851c633a2519304cbeb8dc6170d7ceb61b436625c17fb9b6e74953"
        vocab = "4d777ef5bdc1aa36227abdfb77c3e49e7b9c892d16e1b6bda41c393504828be4"
        data = "278a7ff1248c3618e4bd11a607fc54f7bdc7778854230f3956d3f86bd9db4f3b"
        self.salt = (weights + vocab + ort.__version__ + tokenizers.__version__ + "/mean-v1" + data).encode()
        model = base / "gemma2/model_quantized.onnx"
        verified(model.with_suffix(".onnx_data"), data)
        opts = ort.SessionOptions()
        opts.intra_op_num_threads = 2
        opts.inter_op_num_threads = 1
        self.session = ort.InferenceSession(verified(model, weights), opts,
                                            providers=["CPUExecutionProvider"])
        self.tok = tokenizers.Tokenizer.from_file(verified(model.with_name("tokenizer.json"), vocab))
        self.tok.no_truncation()
        self.tok.no_padding()

    def vector(self, tokens):
        # Fixed single-input inference keeps quantization independent of cache hits.
        ids = np.array([tokens], dtype=np.int64)
        feed = {"input_ids": ids, "attention_mask": np.ones_like(ids)}
        for modality in ("image", "video", "audio"):
            feed[modality + "_features"] = np.empty((0, 512), dtype=np.float32)
        mean = self.session.run(["sentence_embedding"], feed)[0][0]
        norm = np.linalg.norm(mean)
        if not np.isfinite(norm) or norm <= 0:
            raise ValueError("invalid model output")
        return mean / norm

    def windows(self, title, body):
        head = self.tok.encode(title, add_special_tokens=False).ids[:32]
        first_id, last_id = self.tok.encode("").ids
        head = self.tok.encode("title: ", add_special_tokens=False).ids + head
        head += self.tok.encode(" | text: ", add_special_tokens=False).ids
        encoded = self.tok.encode(body, add_special_tokens=False)
        tokens, offsets = encoded.ids, encoded.offsets
        width = self.limit - len(head) - 2
        for start in range(0, len(tokens), width - 24):
            end = min(start + width, len(tokens))
            first = offsets[start][0] if start else 0
            last = offsets[end - 1][1] if end < len(tokens) else len(body)
            yield first, last, [first_id, *head, *tokens[start:end], last_id]
            if end == len(tokens):
                break


def search(req, db):
    encoder = Encoder()
    query = req["query"].strip()
    ids = encoder.tok.encode(encoder.query_prefix + query).ids
    if len(ids) > encoder.limit:
        return {"error": "query"}
    qv = None if req.get("index_only") else encoder.vector(ids)
    semantic_only = req.get("semantic_only", False)
    keywords = set() if semantic_only else terms(query)
    db.execute("PRAGMA trusted_schema=OFF")
    db.execute("PRAGMA secure_delete=ON")
    # Load cached vectors in one bulk read and run ONNX inference OUTSIDE any
    # SQLite write transaction so concurrent hosts never hit database-locked timeouts.
    cache_gen = db.execute("PRAGMA user_version").fetchone()[0]
    cached = {}
    try:
        for row_key, row_data in db.execute("SELECT key, data FROM vectors"):
            cached[row_key] = row_data
    except sqlite3.OperationalError:
        pass
    used_vectors = {}
    recomputed = set()
    ranked = []
    count = computed = 0
    for index, (title, heading, body) in enumerate(req["sections"]):
        best = None
        title_terms = terms(title)
        exact = not semantic_only and heading.casefold() == query.casefold()
        for start, end, tokens in encoder.windows(title, body):
            count += 1
            if count > 4096:
                return {"error": "capacity"}
            key = hashlib.sha256(encoder.salt + np.asarray(tokens, dtype="<i4").tobytes()).digest()
            blob = cached.get(key)
            vec = np.frombuffer(blob, dtype="<f4") if blob and len(blob) == 768 * 4 else None
            if vec is None or not math.isclose(float(np.linalg.norm(vec)), 1, abs_tol=1e-4):
                vec = encoder.vector(tokens)
                blob = vec.astype("<f4").tobytes()
                cached[key] = blob
                recomputed.add(key)
                computed += 1
            used_vectors[key] = blob
            if qv is None:
                continue
            cosine = float(vec @ qv)
            words = terms(body[start:end])
            coverage = len(keywords & (title_terms | words)) / max(1, len(keywords))
            title_hit = len(keywords & title_terms) / max(1, len(keywords))
            if not exact and coverage < 0.5 and cosine < encoder.floor:
                continue
            semantic = max(0, (cosine - encoder.floor) / (1 - encoder.floor))
            score = semantic + 0.38 * coverage + 0.18 * title_hit + int(exact)
            if best is None or score > best[0]:
                best = (score, index, start, end)
        if best:
            ranked.append(best)
    # Acquire the write lock only for the brief atomic verify + persist phase.
    db.execute("BEGIN IMMEDIATE")
    try:
        db.execute("CREATE TABLE IF NOT EXISTS vectors (key BLOB PRIMARY KEY, data BLOB NOT NULL)")
        # The repository edit can finish while an older snapshot computes embeddings.
        # Keep that snapshot from replacing the vectors for the newer profile.
        if req.get("profile"):
            try:
                with open(req["profile"], "rb") as profile:
                    current = hashlib.file_digest(profile, "sha256").hexdigest()
            except OSError:
                db.execute("ROLLBACK")
                return {"error": "profile_changed"}
            if current != req["profile_digest"]:
                db.execute("ROLLBACK")
                return {"error": "profile_changed"}
        # Never persist stale vectors if the vault Markdown notes changed while
        # ONNX inference ran outside the SQLite write transaction.
        if req.get("vault_dir"):
            try:
                cur_vault = vault_digest(req["vault_dir"])
            except OSError:
                db.execute("ROLLBACK")
                return {"error": "vault_changed"}
            if cur_vault != req["vault_digest"]:
                db.execute("ROLLBACK")
                return {"error": "vault_changed"}
        # Verify extracted repository files (e.g. package.json) did not change
        # while ONNX inference ran outside the SQLite write transaction.
        for obs_path, obs_digest in req.get("observed_files") or ():
            try:
                p_obs = Path(obs_path)
                if is_reparse_or_link(p_obs) or not p_obs.is_file():
                    db.execute("ROLLBACK")
                    return {"error": "observed_changed"}
                with p_obs.open("rb") as f_obs:
                    cur_obs = hashlib.file_digest(f_obs, "sha256").hexdigest()
            except OSError:
                db.execute("ROLLBACK")
                return {"error": "observed_changed"}
            if cur_obs != obs_digest:
                db.execute("ROLLBACK")
                return {"error": "observed_changed"}
        cur_gen = db.execute("PRAGMA user_version").fetchone()[0]
        existing = {row[0] for row in db.execute("SELECT key FROM vectors")}
        # Restore any used vector evicted concurrently while this run was outside
        # the transaction, as well as newly computed or repaired vectors.
        to_write = [(k, v) for k, v in used_vectors.items() if k not in existing or k in recomputed]
        if to_write:
            db.executemany("INSERT OR REPLACE INTO vectors VALUES (?,?)", to_write)
        # Only prune stale vectors if no concurrent session committed a newer
        # cache generation while this snapshot ran (avoids deleting vectors
        # freshly indexed for a newly added manifest such as package.json).
        stale = [(key,) for key in existing - used_vectors.keys()] if cur_gen == cache_gen else []
        if stale:
            db.executemany("DELETE FROM vectors WHERE key=?", stale)
        if to_write or stale:
            next_gen = (cur_gen + 1) & 0x7FFFFFFF
            db.execute(f"PRAGMA user_version = {next_gen}")
        db.execute("COMMIT")
    except Exception:
        if db.in_transaction:
            db.execute("ROLLBACK")
        raise
    ranked.sort(key=lambda r: -r[0])
    return {"ranked": [r[1:] for r in ranked[:4]], "computed": computed, "windows": count}


request = json.load(sys.stdin.buffer)
database = sqlite3.connect(request["cache"] or ":memory:", timeout=20, isolation_level=None)
try:
    json.dump(search(request, database), sys.stdout, allow_nan=False)
finally:
    database.close()
