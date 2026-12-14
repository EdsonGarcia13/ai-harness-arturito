"""One offline request. Only model-specific digests and document vectors persist."""
import hashlib
import json
import math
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
    db.execute("BEGIN IMMEDIATE")
    db.execute("CREATE TABLE IF NOT EXISTS vectors (key BLOB PRIMARY KEY, data BLOB NOT NULL)")
    existing = {row[0] for row in db.execute("SELECT key FROM vectors")}
    used = set()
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
            row = db.execute("SELECT data FROM vectors WHERE key=?", (key,)).fetchone()
            vec = np.frombuffer(row[0], dtype="<f4") if row and len(row[0]) == 768 * 4 else None
            if vec is None or not math.isclose(float(np.linalg.norm(vec)), 1, abs_tol=1e-4):
                vec = encoder.vector(tokens)
                db.execute("INSERT OR REPLACE INTO vectors VALUES (?,?)", (key, vec.astype("<f4").tobytes()))
                computed += 1
            used.add(key)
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
    # The repository edit can finish while an older snapshot waits for SQLite.
    # Keep that snapshot from replacing the vectors for the newer profile.
    if req.get("profile"):
        try:
            with open(req["profile"], "rb") as profile:
                current = hashlib.file_digest(profile, "sha256").hexdigest()
        except OSError:
            return {"error": "profile_changed"}
        if current != req["profile_digest"]:
            return {"error": "profile_changed"}
    db.executemany("DELETE FROM vectors WHERE key=?", [(key,) for key in existing - used])
    db.commit()
    ranked.sort(key=lambda r: -r[0])
    return {"ranked": [r[1:] for r in ranked[:4]], "computed": computed, "windows": count}


request = json.load(sys.stdin.buffer)
database = sqlite3.connect(request["cache"] or ":memory:", timeout=20)
try:
    json.dump(search(request, database), sys.stdout, allow_nan=False)
finally:
    database.close()
