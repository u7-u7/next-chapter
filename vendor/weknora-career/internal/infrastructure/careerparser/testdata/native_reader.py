"""Test-only bridge to the real native parser, never a production substitute.

All generated documents are conspicuously synthetic. Run from repository root
with the native docreader dependencies installed. No storage/index/model tools
are invoked. This script does not repair, emulate or stub parser output.
"""
import io
import json
import logging
import socket
import sys
from pathlib import Path

# The helper lives inside testdata; resolve the actual repository package.
sys.path.insert(0, str(Path(__file__).resolve().parents[4]))

def ocr_fixture(kind):
    from reportlab.pdfgen.canvas import Canvas
    from reportlab.lib.utils import ImageReader
    from PIL import Image, ImageDraw, ImageFont

    font_path = (Path(__file__).resolve().parents[4]
                 / "internal/infrastructure/careerpdf/fonts/CareerSansSC-Regular.ttf")
    image = Image.new("RGB", (1275, 1650), "white")
    if kind != "ocr_blank":
        draw = ImageDraw.Draw(image)
        for y, size, line in [(110, 64, "SYNTHETIC SCAN"),
                              (300, 55, "项目经历 本地学习练习"),
                              (490, 47, "Go and PostgreSQL practice")]:
            draw.text((75, y), line, font=ImageFont.truetype(str(font_path), size), fill="black")
    output = io.BytesIO()
    canvas = Canvas(output, pagesize=(612, 792))
    if kind in ("ocr_mixed", "ocr_blank"):
        canvas.drawString(72, 710, "SYNTHETIC CAREER QA ONLY")
        canvas.showPage()
    for _ in range(9 if kind == "ocr_oversize" else 1):
        canvas.drawImage(ImageReader(image), 0, 0, width=612, height=792)
        canvas.showPage()
    canvas.save()
    return output.getvalue()


def fixture(kind):
    if kind.startswith("ocr_"):
        return ocr_fixture(kind)
    if kind == "empty":
        return b""
    if kind == "oversize":
        return b"%PDF-1.4\n" + b"X" * ((10 << 20) + 1 - 9)
    if kind == "malformed_docx":
        return b"SYNTHETIC INVALID DOCX, NOT A ZIP"
    from reportlab.pdfgen.canvas import Canvas
    from reportlab.lib.utils import ImageReader
    from docx import Document
    from PIL import Image, ImageDraw

    buf = io.BytesIO()
    if kind in ("docx", "hyperlink"):

        doc = Document()
        doc.add_paragraph("SYNTHETIC CAREER QA ONLY")
        doc.add_paragraph("Evidence: Python project. Not a real person.")
        if kind == "hyperlink":
            from docx.oxml import OxmlElement
            from docx.oxml.ns import qn
            from docx.opc.constants import RELATIONSHIP_TYPE
            paragraph = doc.add_paragraph()
            link = OxmlElement("w:hyperlink")
            relation = paragraph.part.relate_to("https://example.invalid/synthetic", RELATIONSHIP_TYPE.HYPERLINK, is_external=True)
            link.set(qn("r:id"), relation)
            run = OxmlElement("w:r")
            text = OxmlElement("w:t")
            text.text = "SYNTHETIC INERT LINK"
            run.append(text)
            link.append(run)
            paragraph._p.append(link)
        doc.save(buf)
        return buf.getvalue()
    if kind == "malformed":
        return b"%PDF-1.4\nnot a valid PDF body\n"
    canvas = Canvas(buf)
    if kind == "scanned":
        image = Image.new("RGB", (600, 800), "white")
        ImageDraw.Draw(image).text((40, 40), "SYNTHETIC SCANNED CAREER QA", fill="black")
        canvas.drawImage(ImageReader(image), 0, 0, width=595, height=842)
    else:
        if kind == "mixed":
            canvas.drawString(50, 780, "SYNTHETIC MIXED PDF: REAL TEXT PAGE")
            canvas.showPage()
            image = Image.new("RGB", (600, 800), "white")
            ImageDraw.Draw(image).text((40, 40), "SYNTHETIC SCANNED SECOND PAGE", fill="black")
            canvas.drawImage(ImageReader(image), 0, 0, width=595, height=842)
        else:
            canvas.drawString(50, 780, "SYNTHETIC CAREER QA ONLY")
            canvas.drawString(50, 750, "Evidence: Python project. Not a real person.")
    canvas.save()
    if kind == "encrypted":
        from pypdf import PdfReader, PdfWriter
        writer = PdfWriter()
        writer.append_pages_from_reader(PdfReader(io.BytesIO(buf.getvalue())))
        writer.encrypt("synthetic-test-password")
        output = io.BytesIO()
        writer.write(output)
        return output.getvalue()
    return buf.getvalue()


def parse(file_type):
    from docreader.parser import Parser

    attempted = []
    def no_connect(*_args, **_kwargs):
        attempted.append(True)
        raise RuntimeError("network access is forbidden in native parser test")

    # Verify this file-only parse does not request an outbound connection.
    socket.socket.connect = no_connect
    socket.create_connection = no_connect
    import requests
    requests.sessions.Session.request = no_connect
    logging.disable(logging.CRITICAL)
    content = sys.stdin.buffer.read()
    result = Parser().parse_file("source." + file_type, file_type, content, parser_engine="builtin")
    if attempted:
        raise RuntimeError("native parser attempted a network request")
    output = {
        "MarkdownContent": result.content,
        "Metadata": {str(k): str(v) for k, v in result.metadata.items()},
        "SourceBlocks": [
            {"Start": b["start"], "End": b["end"], "Locator": b["locator"]}
            for b in result.source_blocks
        ],
        "ImageRefs": [{"Filename": "synthetic-image"} for _ in result.images],
    }
    sys.stdout.write(json.dumps(output))


if __name__ == "__main__":
    if sys.argv[1] == "--fixture":
        sys.stdout.buffer.write(fixture(sys.argv[2]))
    else:
        parse(sys.argv[2])
