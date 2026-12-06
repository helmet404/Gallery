from __future__ import annotations

from typing import Protocol

import numpy as np
from PIL import Image


class Backend(Protocol):
    name: str
    dim: int

    def embed_image(self, img: Image.Image) -> np.ndarray: ...
    def embed_text(self, text: str) -> np.ndarray: ...
    def tag(self, vec: np.ndarray) -> list[tuple[str, float]]: ...


def l2(v: np.ndarray) -> np.ndarray:
    v = np.asarray(v, dtype=np.float32)
    n = float(np.linalg.norm(v))
    return v / n if n else v


def load_vocab(path) -> list[str]:
    out, seen = [], set()
    for line in open(path, encoding="utf-8"):
        s = line.strip()
        if s and not s.startswith("#") and s.lower() not in seen:
            seen.add(s.lower())
            out.append(s)
    return out
