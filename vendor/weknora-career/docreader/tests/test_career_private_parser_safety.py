"""Focused privacy regressions; no real user data or network/model service."""
import io
import logging
import os
import tempfile
import unittest
from unittest.mock import patch

from docreader.parser.docx_parser import Docx, DocxParser, LineData


class PrivateDocxTest(unittest.TestCase):
    def test_large_parts_cannot_impersonate_bundled_fonts(self):
        import zipfile
        from docreader.private_service import Rejected, validate
        for name in ("word/fonts/font1.odttf", "word/fonts/font2.odttf", "word/document.xml"):
            with self.subTest(name=name):
                target = io.BytesIO()
                with zipfile.ZipFile(target, "w", zipfile.ZIP_DEFLATED) as archive:
                    archive.writestr(name, b"x" * 10595876)
                with self.assertRaises(Rejected) as error:
                    validate(target.getvalue(), "docx")
                self.assertEqual(error.exception.code, "resource_limit")

    def test_docx_paragraphs_headings_tables_and_native_fallback(self):
        from docx import Document
        from docreader.private_service import docx_text, validate

        def extract(doc):
            file = io.BytesIO()
            doc.save(file)
            data = file.getvalue()
            return docx_text(data) if validate(data, "docx") else None

        doc = Document()
        doc.add_paragraph("工程师").add_run(" · QA")
        doc.add_paragraph("3 年测试经验")
        self.assertEqual(extract(doc), "工程师 · QA\n\n3 年测试经验")
        doc.add_table(rows=1, cols=1).cell(0, 0).text = "表格里的经历"
        self.assertIn("表格里的经历", extract(doc))
        styled = Document()
        styled.add_heading("工作经历", level=1)
        self.assertEqual(extract(styled), "# 工作经历")
        header = Document()
        header.add_paragraph("正文")
        header.sections[0].header.paragraphs[0].text = "页眉"
        self.assertIsNone(extract(header))


class PrivateOCRTest(unittest.TestCase):
    def test_mixed_native_bad_font_and_scan(self):
        """Keep page 1, OCR a broken ToUnicode on page 2 and an image-only page 3."""
        import pypdfium2 as pdfium
        from pypdf import PdfReader, PdfWriter
        from docreader.private_service import State
        from docreader.tests.test_pdf_embedded_images import _pdf_from_objects
        from docreader.tests.test_source_locator_pdf import pdf_fixture

        def stream(data):
            return b"<< /Length %d >>\nstream\n" % len(data) + data + b"\nendstream"

        damaged = _pdf_from_objects([
            b"<< /Type /Catalog /Pages 2 0 R >>",
            b"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
            b"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 380 140] "
            b"/Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
            b"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /ToUnicode 6 0 R >>",
            stream(b"BT /F1 28 Tf 60 70 Td (Career Data Analyst) Tj ET"),
            stream(b"begincmap\n1 begincodespacerange\n<00> <FF>\nendcodespacerange\n"
                   b"1 beginbfrange\n<21> <7E> <E001>\nendbfrange\nendcmap"),
        ])
        with pdfium.PdfDocument(damaged) as pdf:
            page = pdf[0]
            self.assertNotIn("Career", page.get_textpage().get_text_range())
            image = page.render(scale=2).to_pil().convert("RGB")
            scan = io.BytesIO()
            image.save(scan, format="PDF", resolution=144)
        writer = PdfWriter()
        native = pdf_fixture([{"lines": [("SYNTHETIC native 12345", 60, 700)]}])
        for source in (native, damaged, scan.getvalue()):
            writer.append_pages_from_reader(PdfReader(io.BytesIO(source)))
        output = io.BytesIO()
        writer.write(output)
        with tempfile.TemporaryDirectory() as directory:
            state = State("synthetic", directory, local_pdf_ocr=True)
            result = state.run("mixed", "pdf", output.getvalue())
        self.assertNotIn("code", result)
        self.assertEqual(result["Metadata"]["ocr_page_count"], "2")
        self.assertTrue(result["MarkdownContent"].startswith("SYNTHETIC native 12345"))
        self.assertEqual(result["MarkdownContent"].count("Career Data Analyst"), 2)
        partial = [block["Locator"]["page"] for block in result["SourceBlocks"]
                   if block["Locator"].get("partial")]
        self.assertEqual(partial, [2, 3])


class CareerPrivateParserSafetyTest(unittest.TestCase):
    def test_docx_logs_counts_not_private_section_text(self):
        secret = "SYNTHETIC-PRIVATE-SECTION-DO-NOT-LOG"
        # Exercise the exact native result/logging path without needing an IPC
        # worker. Parsing correctness is covered by the real-document Go test.
        with patch.object(Docx, "__call__", return_value=([LineData(text=secret)], secret)):
            with self.assertLogs("docreader.parser.docx_parser", logging.INFO) as captured:
                result = DocxParser(file_name="source.docx").parse_into_text(b"synthetic fixture")
        self.assertIn(secret, result.content)
        self.assertNotIn(secret, "\n".join(captured.output))
        self.assertTrue(any("characters" in line for line in captured.output))

    def test_failed_native_worker_removes_private_temp_original(self):
        parser = Docx()
        with tempfile.TemporaryDirectory() as root:
            original = os.path.join(root, "synthetic-private.docx")
            with open(original, "wb") as output:
                output.write(b"SYNTHETIC PRIVATE ORIGINAL")
            with patch.object(parser, "_check_document_has_images", return_value=False), \
                 patch.object(parser, "_prepare_document_sharing", return_value=original), \
                 patch.object(parser, "_prepare_multiprocess_args", return_value=[]), \
                 patch.object(parser, "_execute_multiprocess_tasks", side_effect=RuntimeError("synthetic worker failure")):
                with self.assertRaisesRegex(RuntimeError, "synthetic worker failure"):
                    parser._process_document(b"synthetic", [0], 0, 1, 1)
            self.assertFalse(os.path.exists(original))


if __name__ == "__main__":
    unittest.main()
