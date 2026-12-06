"""Gallery AI microservice: auto-tagging, embeddings (semantic search), faces and OCR.

Internal only. Bind to 127.0.0.1 (or a private network) and set AI_TOKEN; the Go API is the only client.
Images are never uploaded here: the Go server passes a path relative to the shared data directory.
"""
from __future__ import annotations

import hmac
import logging
import threading
from contextlib import asynccontextmanager
from pathlib import Path

import numpy as np
from fastapi import Depends, FastAPI, Header, HTTPException
from PIL import Image, ImageOps
from pydantic import BaseModel, Field

from .backends import make_backend
from .config import Settings

log = logging.getLogger("gallery-ai")
logging.basicConfig(level=logging.INFO, format="%(asctime)s %(name)s %(levelname)s %(message)s")

settings = Settings()
Image.MAX_IMAGE_PIXELS = settings.max_pixels

state: dict = {"backend": None, "faces": None, "ocr": None, "sem": threading.BoundedSemaphore(settings.concurrency)}


@asynccontextmanager
async def lifespan(app: FastAPI):
    if not settings.token:
        log.warning("AI_TOKEN is not set: anything that can reach this port can use the service")
    state["backend"] = make_backend(settings)
    if settings.enable_faces and settings.backend != "dummy":
        try:
            from .faces import FaceEngine

            state["faces"] = FaceEngine(settings)
            log.info("face engine ready")
        except Exception as e:  # missing model / offline: run without faces
            log.warning("faces disabled: %s", e)
    if settings.enable_ocr and settings.backend != "dummy":
        try:
            from .ocr import OcrEngine

            state["ocr"] = OcrEngine(settings)
            log.info("ocr engine ready")
        except Exception as e:
            log.warning("ocr disabled: %s", e)
    yield


app = FastAPI(title="gallery-ai", version="1.0.0", lifespan=lifespan, docs_url=None, redoc_url=None, openapi_url=None)


def auth(x_internal_token: str | None = Header(default=None)):
    if settings.token and not (x_internal_token and hmac.compare_digest(x_internal_token, settings.token)):
        raise HTTPException(401, "bad token")


def resolve(rel: str) -> Path:
    root = settings.data_root
    try:
        p = (root / rel).resolve()
        p.relative_to(root)
    except (ValueError, OSError):
        raise HTTPException(400, "path outside data root")
    if not p.is_file():
        raise HTTPException(404, "file not found")
    if p.stat().st_size > 200 * 1024 * 1024:
        raise HTTPException(413, "file too large")
    return p


def load_image(p: Path) -> Image.Image:
    try:
        img = Image.open(p)
        img.load()
    except Exception as e:
        raise HTTPException(422, f"cannot decode image: {e}")
    img = ImageOps.exif_transpose(img)
    if max(img.size) > 2048:
        img.thumbnail((2048, 2048))
    return img.convert("RGB")


class AnalyzeReq(BaseModel):
    path: str
    tasks: list[str] = Field(default_factory=lambda: ["tags", "embed", "faces", "ocr"])


class TextReq(BaseModel):
    text: str = Field(min_length=1, max_length=500)


@app.get("/healthz")
def healthz():
    b = state["backend"]
    return {"status": "ok" if b else "loading", "backend": getattr(b, "name", None), "dim": getattr(b, "dim", None),
            "faces": state["faces"] is not None, "ocr": state["ocr"] is not None,
            "labels": len(getattr(b, "labels", []) or [])}


@app.post("/v1/analyze", dependencies=[Depends(auth)])
def analyze(req: AnalyzeReq):
    b = state["backend"]
    img = load_image(resolve(req.path))
    out: dict = {"tags": [], "embedding": None, "model": b.name, "faces": [], "ocr": "", "ran": []}
    with state["sem"]:
        want = set(req.tasks)
        if want & {"tags", "embed"}:
            vec = b.embed_image(img)
            if "embed" in want:
                out["embedding"] = [round(float(x), 5) for x in vec]
                out["ran"].append("embed")
            if "tags" in want:
                out["tags"] = [{"name": n, "score": round(s, 4)} for n, s in b.tag(vec)]
                out["ran"].append("tags")
        if "faces" in want and state["faces"] is not None:
            out["faces"] = state["faces"].analyze(img)
            out["ran"].append("faces")
        if "ocr" in want and state["ocr"] is not None:
            out["ocr"] = state["ocr"].read(img)
            out["ran"].append("ocr")
    return out


@app.post("/v1/embed/text", dependencies=[Depends(auth)])
def embed_text(req: TextReq):
    with state["sem"]:
        v = state["backend"].embed_text(req.text)
    return {"embedding": [round(float(x), 5) for x in v], "model": state["backend"].name}
