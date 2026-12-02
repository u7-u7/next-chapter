"""Generate synthetic JD original files only; never emulate parser output."""
import io
import sys

lines = ["SYNTHETIC CAREER QA ONLY", "Requirements", "- Python project experience", "- No prior employment required"]
buf = io.BytesIO()
if sys.argv[1] == "docx":
    from docx import Document
    doc = Document()
    for line in lines:
        doc.add_paragraph(line)
    doc.save(buf)
elif sys.argv[1] == "pdf":
    from reportlab.pdfgen.canvas import Canvas
    canvas = Canvas(buf)
    for i, line in enumerate(lines):
        canvas.drawString(50, 780 - 30 * i, line)
    canvas.save()
else:
    raise ValueError("unsupported synthetic fixture type")
sys.stdout.buffer.write(buf.getvalue())
