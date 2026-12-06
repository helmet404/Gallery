"""CLIP ViT-B/32 via ONNX (fastembed): one model gives image embeddings (semantic search),
text embeddings (queries) and zero-shot tags (image vs. a vocabulary of labels).
No PyTorch needed."""
from __future__ import annotations

import hashlib
import logging
import threading

import numpy as np
from PIL import Image

from .base import l2, load_vocab

log = logging.getLogger("gallery-ai")

IMAGE_MODEL = "Qdrant/clip-ViT-B-32-vision"
TEXT_MODEL = "Qdrant/clip-ViT-B-32-text"
LOGIT_SCALE = 100.0  # CLIP's learned temperature


class ClipBackend:
    name = "clip-vit-b-32"
    dim = 512

    def __init__(self, settings):
        from fastembed import ImageEmbedding, TextEmbedding  # imported lazily: heavy

        self.s = settings
        cache = str(settings.model_dir / "fastembed")
        log.info("loading CLIP models (first run downloads ~350 MB to %s)", cache)
        self._lock = threading.Lock()  # tokenizers are not re-entrant
        self._img = ImageEmbedding(model_name=IMAGE_MODEL, cache_dir=cache)
        self._txt = TextEmbedding(model_name=TEXT_MODEL, cache_dir=cache)
        self.labels = load_vocab(settings.vocab_file)
        self._label_vecs = self._vocab_matrix()
        log.info("CLIP ready: %d tag labels", len(self.labels))

    def _vocab_matrix(self) -> np.ndarray:
        h = hashlib.sha1("\n".join(self.labels).encode()).hexdigest()[:12]
        cache = self.s.model_dir / f"vocab-{h}.npy"
        if cache.exists():
            return np.load(cache)
        prompts = [f"a photo of {l}" for l in self.labels]
        with self._lock:
            vecs = np.stack([np.asarray(v, dtype=np.float32) for v in self._txt.embed(prompts)])
        vecs = vecs / np.linalg.norm(vecs, axis=1, keepdims=True)
        self.s.model_dir.mkdir(parents=True, exist_ok=True)
        np.save(cache, vecs)
        return vecs

    def embed_image(self, img: Image.Image) -> np.ndarray:
        with self._lock:
            v = next(iter(self._img.embed([img.convert("RGB")])))
        return l2(v)

    def embed_text(self, text: str) -> np.ndarray:
        with self._lock:
            v = next(iter(self._txt.embed([text])))
        return l2(v)

    def tag(self, vec: np.ndarray) -> list[tuple[str, float]]:
        cos = self._label_vecs @ vec
        logits = LOGIT_SCALE * cos
        logits -= logits.max()
        p = np.exp(logits)
        p /= p.sum()
        out = []
        for i in np.argsort(-p)[: self.s.tag_top_k]:
            if p[i] >= self.s.tag_min_prob and cos[i] >= self.s.tag_min_cos:
                out.append((self.labels[i], float(p[i])))
        return out
