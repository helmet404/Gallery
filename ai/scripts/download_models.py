#!/usr/bin/env python3
"""Pre-download all models so the first request is fast (and works offline afterwards).

    AI_MODEL_DIR=/var/lib/gallery-ai/models python scripts/download_models.py
"""
import logging
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
logging.basicConfig(level=logging.INFO)

from app.config import Settings  # noqa: E402
from app.faces import ensure_models  # noqa: E402

s = Settings()
print("face models ->", s.model_dir)
ensure_models(s.model_dir)
print("CLIP + vocabulary ->", s.model_dir / "fastembed")
from app.backends.clip import ClipBackend  # noqa: E402

ClipBackend(s)
print("done")
