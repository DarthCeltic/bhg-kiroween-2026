import unittest

from check_text_integrity import inspect_text, is_sensitive_environment_file, requires_final_newline


class TextIntegrityTests(unittest.TestCase):
    def test_sensitive_env_file_is_excluded_before_read(self):
        self.assertTrue(is_sensitive_environment_file(".env"))
        self.assertFalse(is_sensitive_environment_file(".env.example"))

    def test_valid_unicode_punctuation_is_accepted(self):
        self.assertEqual(inspect_text("valid.md", "BHG · dates — “quotes” € 1920×1080\n".encode("utf-8")), [])

    def test_crlf_and_bare_cr_are_rejected(self):
        crlf = inspect_text("crlf.md", b"first\r\nsecond\n")
        bare_cr = inspect_text("bare-cr.md", b"first\rsecond\n")
        self.assertTrue(any("CRLF" in error for error in crlf))
        self.assertTrue(any("bare CR" in error for error in bare_cr))

    def test_mojibake_and_replacement_character_are_rejected(self):
        broken = "Rate \u00c2\u00b7 USD 10 \u00e2\u20ac\u2013 12 \ufffd\n"
        errors = inspect_text("broken.md", broken.encode("utf-8"))
        self.assertGreaterEqual(len(errors), 3)
        self.assertTrue(all("mojibake" in error for error in errors))

    def test_windows_1252_mojibake_for_multiplication_sign_is_rejected(self):
        broken = "1920\u00c3\u20141080\n"
        errors = inspect_text("broken.md", broken.encode("utf-8"))
        self.assertTrue(any("mojibake" in error for error in errors))

    def test_invalid_utf8_bom_and_missing_newline_are_rejected(self):
        invalid = inspect_text("invalid.txt", b"\xef\xbb\xbftext\xff")
        self.assertTrue(any("BOM" in error for error in invalid))
        self.assertTrue(any("final LF" in error for error in invalid))
        self.assertTrue(any("invalid UTF-8" in error for error in invalid))

    def test_generated_minified_bundle_may_omit_final_newline(self):
        self.assertEqual(inspect_text("bundle.js", b"(()=>{})()", require_final_newline=False), [])

    def test_vite_entry_and_lazy_chunks_may_omit_final_newline(self):
        for path in (
            "internal/experience/ui/static/commitments/assets/index-CC9LD8Lo.js",
            "internal/experience/ui/static/commitments/assets/WatchCorrectionDraftPanel-zitLiBST.js",
            "internal/experience/ui/static/continuity/assets/index-DY4jli0T.js",
        ):
            self.assertFalse(requires_final_newline(path), path)
            self.assertEqual(inspect_text(path, b"(()=>{})()", require_final_newline=requires_final_newline(path)), [])

        for path in (
            "internal/experience/ui/static/commitments/service-worker.js",
            "internal/experience/ui/static/commitments/assets/custom.js",
            "apps/commitments/src/WatchCorrectionDraftPanel.tsx",
        ):
            self.assertTrue(requires_final_newline(path), path)
            self.assertTrue(
                any("missing final LF" in error for error in inspect_text(path, b"code", require_final_newline=requires_final_newline(path))),
                path,
            )

    def test_unexpected_control_characters_are_rejected(self):
        errors = inspect_text("control.txt", b"first\x1bsecond\n")
        self.assertTrue(any("control character" in error for error in errors))


if __name__ == "__main__":
    unittest.main()
