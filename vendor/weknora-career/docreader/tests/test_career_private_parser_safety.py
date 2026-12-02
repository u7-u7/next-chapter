"""Focused privacy regressions; no real user data or network/model service."""
import logging
import os
import tempfile
import unittest
from unittest.mock import patch

from docreader.parser.docx_parser import Docx, DocxParser, LineData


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
