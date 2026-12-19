"""Exercise the native packager's offline and permission boundaries."""
import hashlib
import os
from pathlib import Path
import runpy
import stat
import subprocess
import tempfile
import unittest
from unittest.mock import patch


DEB = Path(__file__).resolve().parents[1] / "deploy/deb"


class StageTest(unittest.TestCase):
    def test_rapidocr_uses_only_intact_local_resources(self):
        adapter = runpy.run_path(str(DEB / "rapidocr_offline.py"))
        with tempfile.TemporaryDirectory() as tmp, patch("socket.getaddrinfo") as dns, \
                patch("socket.socket.connect") as connect:
            model = Path(tmp) / "model.onnx"
            params = adapter["DownloadFileInput"](
                file_url="https://example.invalid/model", logger=None, save_path=model,
                sha256=hashlib.sha256(b"intact").hexdigest())
            run = adapter["DownloadFile"].run
            with self.assertRaisesRegex(RuntimeError, "model.onnx.*reinstall"):
                run(params)
            self.assertFalse(model.exists())
            model.write_bytes(b"damaged")
            with self.assertRaisesRegex(RuntimeError, "model.onnx.*reinstall"):
                run(params)
            self.assertEqual(model.read_bytes(), b"damaged")
            model.write_bytes(b"intact")
            run(params)
            dns.assert_not_called()
            connect.assert_not_called()

    @unittest.skipUnless(os.name == "posix", "requires Unix permissions")
    def test_stage_reports_bad_models_even_with_strict_umask(self):
        with tempfile.TemporaryDirectory() as tmp:
            assets = Path(tmp) / "assets"
            assets.mkdir(mode=0o700)
            models = assets / "lib/python3.10/site-packages/rapidocr/models"
            models.mkdir(parents=True)
            (models / "PP-OCRv6_det_small.onnx").write_bytes(b"damaged")
            result = subprocess.run(["bash", str(DEB / "stage.sh"), tmp], umask=0o077,
                                    capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("PP-OCRv6_det_small.onnx: FAILED", result.stderr)
            self.assertIn("PP-OCRv6_rec_small.onnx: FAILED", result.stderr)
            root = Path(result.stdout.strip())
            for directory in [".", "DEBIAN", "opt/milku", "opt/milku/lib", "usr/lib/systemd/system"]:
                self.assertEqual(stat.S_IMODE((root / directory).stat().st_mode), 0o755)


if __name__ == "__main__":
    unittest.main()
