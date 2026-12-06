"""Deterministic fake backend for tests and for trying the pipeline without model downloads.
Images are 'understood' only by colour: red/green/blue/... plus dark/bright. Text queries that use
those words land near matching images, so semantic search can be exercised end to end."""
from __future__ import annotations

import hashlib

import numpy as np
from PIL import Image

from .base import l2

WORDS = ["red", "orange", "yellow", "green", "cyan", "blue", "purple", "pink", "gray", "dark", "bright", "colorful"]
DIM = 512


def _wordvec(word: str) -> np.ndarray:
    seed = int.from_bytes(hashlib.sha256(word.encode()).digest()[:8], "little")
    return l2(np.random.default_rng(seed).standard_normal(DIM).astype(np.float32))


class DummyBackend:
    name = "dummy-colour"
    dim = DIM

    def __init__(self, settings):
        self.s = settings

    def _describe(self, img: Image.Image) -> dict[str, float]:
        small = img.convert("RGB").resize((32, 32))
        hsv = np.asarray(small.convert("HSV"), dtype=np.float32) / 255.0
        h, s, v = hsv[..., 0].ravel() * 360, hsv[..., 1].ravel(), hsv[..., 2].ravel()
        out: dict[str, float] = {}
        coloured = s > 0.35
        bins = [("red", 345, 15), ("orange", 15, 40), ("yellow", 40, 70), ("green", 70, 165), ("cyan", 165, 200),
                ("blue", 200, 265), ("purple", 265, 305), ("pink", 305, 345)]
        for name, lo, hi in bins:
            m = ((h >= lo) & (h < hi)) if lo < hi else ((h >= lo) | (h < hi))
            share = float((m & coloured & (v > 0.2)).mean())
            if share > 0.08:
                out[name] = share
        if float((s <= 0.35).mean()) > 0.5:
            out["gray"] = 0.5
        if float(v.mean()) < 0.3:
            out["dark"] = 0.6
        elif float(v.mean()) > 0.75:
            out["bright"] = 0.6
        if len([k for k in out if k in {b[0] for b in bins}]) >= 4:
            out["colorful"] = 0.5
        return out

    def embed_image(self, img: Image.Image) -> np.ndarray:
        d = self._describe(img)
        v = np.zeros(DIM, dtype=np.float32)
        for w, wt in d.items():
            v += wt * _wordvec(w)
        v += 0.05 * _wordvec("img-" + hashlib.md5(img.tobytes()[:4096]).hexdigest())  # per-image noise
        return l2(v)

    def embed_text(self, text: str) -> np.ndarray:
        v = np.zeros(DIM, dtype=np.float32)
        for tok in text.lower().split():
            tok = tok.strip(".,;:!?")
            v += _wordvec(tok if tok in WORDS else "other-" + tok) * (1.0 if tok in WORDS else 0.05)
        return l2(v)

    def tag(self, vec: np.ndarray) -> list[tuple[str, float]]:
        scored = sorted(((w, float(vec @ _wordvec(w))) for w in WORDS), key=lambda x: -x[1])
        return [(w, s) for w, s in scored if s > 0.25][: self.s.tag_top_k]
