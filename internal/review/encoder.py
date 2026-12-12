"""Offline, one-shot cosine scoring for multilingual MiniLM. No note cache."""
import json
import sys
from pathlib import Path

model = Path(sys.argv[1])
sys.path.insert(0, str(model / "packages"))
import numpy as np
import onnxruntime as ort
from tokenizers import Tokenizer

opts = ort.SessionOptions()
opts.intra_op_num_threads = 2
opts.inter_op_num_threads = 1
session = ort.InferenceSession(str(model / "model_quint8_avx2.onnx"), opts,
                               providers=["CPUExecutionProvider"])
tok = Tokenizer.from_file(str(model / "tokenizer.json"))
tok.enable_truncation(max_length=128)
tok.enable_padding(pad_id=tok.token_to_id("<pad>"), pad_token="<pad>")
texts = json.load(sys.stdin.buffer)
vectors = []
for start in range(0, len(texts), 8):
    batch = tok.encode_batch(texts[start:start + 8])
    ids = np.array([t.ids for t in batch], dtype=np.int64)
    mask = np.array([t.attention_mask for t in batch], dtype=np.int64)
    hidden = session.run(None, {"input_ids": ids, "attention_mask": mask,
                                "token_type_ids": np.zeros_like(ids)})[0]
    weights = mask[..., None].astype(np.float32)
    mean = (hidden * weights).sum(axis=1) / weights.sum(axis=1).clip(min=1)
    vectors.append(mean / np.linalg.norm(mean, axis=1, keepdims=True).clip(min=1e-9))
v = np.vstack(vectors)
json.dump((v[1:] @ v[0]).tolist(), sys.stdout, allow_nan=False)
