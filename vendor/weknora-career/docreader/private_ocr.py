"""Local PDF transcription for the isolated Career worker."""

import hashlib
import io
import math
from contextlib import closing
from pathlib import Path
from unicodedata import category

from pypdfium2 import PdfDocument, PdfPage
from pypdfium2.raw import FPDFText_HasUnicodeMapError

MAX_SCANNED_PAGES = 8
MAX_PAGE_EDGE = 1800
MIN_LINE_SCORE = 0.65

# The locked wheel carries all three Apache-licensed weights. Absolute,
# hash-checked paths avoid RapidOCR's downloadable model defaults.
MODELS = {
    "Det": ("PP-OCRv6_det_small.onnx", "090f04abcd9d9a7498bc4ebf677e4cb9bdce1fe4197ddb7e529f1ef44e1ff94f"),
    "Cls": ("ch_ppocr_mobile_v2.0_cls_mobile.onnx", "e47acedf663230f8863ff1ab0e64dd2d82b838fceb5957146dab185a89d6215c"),
    "Rec": ("PP-OCRv6_rec_small.onnx", "6f327246b50388f3c176ae304bd95767ea6dc0c9ae92153ef8cbe210b3c14884"),
}


class UnreadableScan(Exception):
    """The scan does not yield a usable transcription for every scanned page."""


class TooManyScans(Exception):
    """The document needs more raster pages than one worker can process."""


def needs_font_ocr(page: PdfPage, text: str) -> bool:
    """Detect systematic mapping failures, without guessing the source language.

    A few icon-font bullets or logos do not warrant replacing a native page.
    Count each signal separately: a broken mapping may also produce U+FFFD.
    """
    visible = sum(not ch.isspace() for ch in text)
    threshold = max(4, math.ceil(visible * 0.02))
    damaged = sum(ch == "\ufffd" or (ch not in "\t\n\r" and category(ch) in ("Cc", "Co", "Cs"))
                  for ch in text)
    if damaged >= threshold:
        return True
    # PDFium may return ordinary-looking code points for unmapped glyphs.
    with closing(page.get_textpage()) as layer:
        errors = 0
        for index in range(layer.count_chars()):
            if FPDFText_HasUnicodeMapError(layer, index) == 1:
                errors += 1
                if errors >= threshold:
                    return True
    return False


def model_params() -> dict:
    import rapidocr

    root = Path(rapidocr.__file__).resolve().parent / "models"
    params = {
        "EngineConfig.onnxruntime.intra_op_num_threads": 1,
        "EngineConfig.onnxruntime.inter_op_num_threads": 1,
        "Det.limit_type": "max",
        "Det.limit_side_len": 1536,
    }
    for stage, (filename, expected) in MODELS.items():
        path = root / filename
        with path.open("rb") as stream:
            digest = hashlib.sha256()
            for chunk in iter(lambda: stream.read(1 << 20), b""):
                digest.update(chunk)
            if digest.hexdigest() != expected:
                raise ValueError("Unexpected bundled OCR weight")
        params[f"{stage}.model_path"] = str(path)
    return params


def _render(page: PdfPage) -> bytes:
    width, height = page.get_size()
    if not all(math.isfinite(n) and n > 0 for n in (width, height)):
        raise UnreadableScan
    scale = min(150 / 72, MAX_PAGE_EDGE / max(width, height))
    with closing(page.render(scale=scale, draw_annots=False)) as bitmap:
        with bitmap.to_pil().convert("RGB") as image, io.BytesIO() as stream:
            image.save(stream, format="PNG")
            return stream.getvalue()


def _recognize(ocr, image: bytes) -> str:
    result = ocr(image, use_det=True, use_cls=True, use_rec=True, text_score=0.0)
    if result.txts is None or result.scores is None:
        raise UnreadableScan
    lines = []
    for text, score in zip(result.txts, result.scores, strict=True):
        line = text.strip()
        if (not line or not MIN_LINE_SCORE <= float(score) <= 1
                or any(category(ch) in ("Cc", "Cf") for ch in line)):
            # A dubious line may carry a date, number, or negation. Require
            # a readable source instead of silently dropping the line.
            raise UnreadableScan
        lines.append(line)
    if not lines:
        raise UnreadableScan
    return "\n".join(lines)


def transcribe_pages(pdf: PdfDocument, indices: list[int]) -> dict[int, str]:
    from rapidocr import RapidOCR

    if len(indices) > MAX_SCANNED_PAGES:
        raise TooManyScans
    ocr = RapidOCR(params=model_params())
    text = {}
    for i in indices:
        with closing(pdf[i]) as page:
            image = _render(page)
        text[i] = _recognize(ocr, image)
    return text
