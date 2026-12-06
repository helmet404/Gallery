"""Settings, read once from the environment."""
import os
from dataclasses import dataclass, field
from pathlib import Path


def _bool(name: str, default: bool) -> bool:
    v = os.environ.get(name)
    return default if v is None else v.strip().lower() in ("1", "true", "yes", "on")


@dataclass(frozen=True)
class Settings:
    # Shared secret the Go API sends in X-Internal-Token. Strongly recommended.
    token: str = field(default_factory=lambda: os.environ.get("AI_TOKEN", ""))
    # Directory the Go server stores files in (gallery data dir). Requests may only name files below it.
    data_root: Path = field(default_factory=lambda: Path(os.environ.get("AI_DATA_ROOT", "./data")).resolve())
    backend: str = field(default_factory=lambda: os.environ.get("AI_BACKEND", "clip"))  # clip | dummy
    model_dir: Path = field(default_factory=lambda: Path(os.environ.get("AI_MODEL_DIR", "./models")).resolve())
    enable_faces: bool = field(default_factory=lambda: _bool("AI_FACES", True))
    enable_ocr: bool = field(default_factory=lambda: _bool("AI_OCR", True))
    ocr_langs: str = field(default_factory=lambda: os.environ.get("AI_OCR_LANGS", "eng"))
    tag_top_k: int = field(default_factory=lambda: int(os.environ.get("AI_TAG_TOP_K", "8")))
    tag_min_prob: float = field(default_factory=lambda: float(os.environ.get("AI_TAG_MIN_PROB", "0.05")))
    tag_min_cos: float = field(default_factory=lambda: float(os.environ.get("AI_TAG_MIN_COS", "0.19")))
    vocab_file: Path = field(default_factory=lambda: Path(os.environ.get("AI_VOCAB", str(Path(__file__).with_name("vocab.txt")))))
    face_min_score: float = field(default_factory=lambda: float(os.environ.get("AI_FACE_MIN_SCORE", "0.85")))
    face_min_px: int = field(default_factory=lambda: int(os.environ.get("AI_FACE_MIN_PX", "40")))
    concurrency: int = field(default_factory=lambda: int(os.environ.get("AI_CONCURRENCY", "2")))
    max_pixels: int = 120_000_000
