"""Face detection (YuNet) + recognition embeddings (SFace) with OpenCV only."""
from __future__ import annotations

import logging
import threading
import urllib.request
from pathlib import Path

import numpy as np

log = logging.getLogger("gallery-ai")

MODELS = {
    "face_detection_yunet_2023mar.onnx": "https://huggingface.co/opencv/face_detection_yunet/resolve/main/face_detection_yunet_2023mar.onnx",
    "face_recognition_sface_2021dec.onnx": "https://huggingface.co/opencv/face_recognition_sface/resolve/main/face_recognition_sface_2021dec.onnx",
}


def ensure_models(model_dir: Path) -> dict[str, Path]:
    model_dir.mkdir(parents=True, exist_ok=True)
    out = {}
    for name, url in MODELS.items():
        p = model_dir / name
        if not p.exists() or p.stat().st_size < 100_000:
            log.info("downloading %s", name)
            tmp = p.with_suffix(".part")
            with urllib.request.urlopen(url, timeout=120) as r, open(tmp, "wb") as f:
                while chunk := r.read(1 << 20):
                    f.write(chunk)
            tmp.replace(p)
        out[name] = p
    return out


class FaceEngine:
    MAX_SIDE = 1280

    def __init__(self, settings):
        import cv2

        self.cv2 = cv2
        self.s = settings
        paths = ensure_models(settings.model_dir)
        self._det = cv2.FaceDetectorYN.create(str(paths["face_detection_yunet_2023mar.onnx"]), "", (320, 320),
                                              score_threshold=0.7, nms_threshold=0.3, top_k=60)
        self._rec = cv2.FaceRecognizerSF.create(str(paths["face_recognition_sface_2021dec.onnx"]), "")
        self._lock = threading.Lock()

    def analyze(self, pil_img) -> list[dict]:
        cv2 = self.cv2
        rgb = np.asarray(pil_img.convert("RGB"))
        bgr = cv2.cvtColor(rgb, cv2.COLOR_RGB2BGR)
        h0, w0 = bgr.shape[:2]
        scale = min(1.0, self.MAX_SIDE / max(h0, w0))
        if scale < 1.0:
            bgr = cv2.resize(bgr, (int(w0 * scale), int(h0 * scale)), interpolation=cv2.INTER_AREA)
        h, w = bgr.shape[:2]
        out = []
        with self._lock:
            self._det.setInputSize((w, h))
            _, dets = self._det.detect(bgr)
            if dets is None:
                return []
            for d in dets:
                x, y, bw, bh, score = float(d[0]), float(d[1]), float(d[2]), float(d[3]), float(d[14])
                if score < self.s.face_min_score or min(bw, bh) < self.s.face_min_px * scale:
                    continue
                aligned = self._rec.alignCrop(bgr, d)
                feat = self._rec.feature(aligned).flatten().astype(np.float32)
                n = float(np.linalg.norm(feat))
                if n == 0:
                    continue
                x0, y0 = max(0.0, x / w), max(0.0, y / h)
                out.append({
                    "box": [round(x0, 5), round(y0, 5), round(min(bw / w, 1 - x0), 5), round(min(bh / h, 1 - y0), 5)],
                    "score": round(score, 4),
                    "embedding": [round(float(v), 6) for v in feat / n],
                })
        return out
