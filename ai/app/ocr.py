"""OCR via Tesseract (apt install tesseract-ocr). Keeps only confident words so photos don't fill the index with noise."""
from __future__ import annotations

import logging

log = logging.getLogger("gallery-ai")


class OcrEngine:
    def __init__(self, settings):
        import pytesseract

        self.t = pytesseract
        self.langs = settings.ocr_langs
        self.t.get_tesseract_version()  # raises if the binary is missing

    def read(self, pil_img, min_conf: int = 65) -> str:
        img = pil_img.convert("L")
        if max(img.size) > 2200:
            img.thumbnail((2200, 2200))
        try:
            data = self.t.image_to_data(img, lang=self.langs, config="--psm 11", output_type=self.t.Output.DICT, timeout=25)
        except RuntimeError:  # timeout
            return ""
        words = []
        for txt, conf in zip(data["text"], data["conf"]):
            txt = (txt or "").strip()
            try:
                c = float(conf)
            except (TypeError, ValueError):
                continue
            if c >= min_conf and len(txt) >= 3 and sum(ch.isalnum() for ch in txt) >= 3:
                words.append(txt)
        return " ".join(words)[:4000]
