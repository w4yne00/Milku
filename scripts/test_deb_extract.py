"""Exercise the native packager against a small docker save archive."""
import io
import json
from pathlib import Path
import sys
import tarfile
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from deploy.deb.extract import extract


def tar(entries):
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w") as archive:
        for name, value in entries:
            info = tarfile.TarInfo(name)
            if isinstance(value, tuple):
                info.type, info.linkname = value
                archive.addfile(info)
            else:
                info.size = len(value)
                archive.addfile(info, io.BytesIO(value))
    return buf.getvalue()


class ExtractTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name) / "assets"

    def extract(self, *layers, docreader=(), commit="f28011414e73"):
        config = {"architecture": "amd64", "os": "linux", "config": {"Env": [
            "DOCREADER_VERSION=0.9.1", f"DOCREADER_COMMIT_ID={commit}", "EXTRA=ignored"]}}
        entries = [("config", json.dumps(config).encode())]
        manifest = []
        for service, contents in (("app", layers), ("frontend", []), ("docreader", [docreader])):
            names = []
            for i, files in enumerate(contents):
                names.append(f"{service}-{i}")
                entries.append((names[-1], tar(files)))
            manifest.append({"Config": "config", "RepoTags": [f"milku/{service}:0.9.1-f28011414e73"],
                             "Layers": names})
        entries.append(("manifest.json", json.dumps(manifest).encode()))
        archive = self.root.parent / "images.tar"
        archive.write_bytes(tar(entries))
        extract(archive, self.root, "0.9.1-f28011414e73")

    def test_whiteout_and_hardlink(self):
        self.extract([("app/config/old", b"old")],
                     [("app/config/.wh.old", b""), ("app/config/current", b"new"),
                      ("app/config/alias", (tarfile.LNKTYPE, "app/config/current"))])
        config = self.root / "app/config"
        self.assertEqual(sorted(p.name for p in config.iterdir()), ["alias", "current"])
        self.assertTrue((config / "alias").samefile(config / "current"))

    def test_opaque_and_parent_whiteouts_only_hide_lower_entries(self):
        self.extract([("app/config/dir/stale", b"x"), ("app/config/deleted/sub/file", b"x")],
                     [("./app/config/dir/new", b"y"), ("app/config/dir/.wh..wh..opq", b""),
                      ("app/config/.wh.deleted", b"")])
        config = self.root / "app/config"
        self.assertEqual(list((config / "dir").iterdir()), [config / "dir/new"])
        self.assertFalse((config / "deleted").exists())

    def test_hardlink_keeps_lower_contents_when_target_replaced(self):
        self.extract([("other", b"original"), ("app/config/copy", (tarfile.LNKTYPE, "other"))],
                     [("other", b"updated")])
        self.assertEqual((self.root / "app/config/copy").read_bytes(), b"original")

    def test_unsafe_entries_are_rejected(self):
        for entry in [("app/config/../../../escape", b"oops"),
                      ("app/config/link", (tarfile.SYMTYPE, "../../../escape")),
                      ("app/config/link", (tarfile.LNKTYPE, "../escape"))]:
            with self.subTest(entry=entry), self.assertRaises(ValueError):
                self.extract([entry])

    def test_records_actual_images_and_debian_owners(self):
        lib = "usr/lib/x86_64-linux-gnu/libx265.so.199"
        self.extract([("usr/local/bin/migrate", b"cli")], docreader=[
            (r"usr/lib/systemd/system/system-systemd\x2dcryptsetup.slice", b"ignored"),
            (lib, b"elf"), ("usr/share/doc/libx265-199/copyright", b"notice"),
            ("var/lib/dpkg/info/libx265-199:amd64.list", f"/{lib}\n".encode()),
            ("var/lib/dpkg/status", b"Package: libx265-199\nSource: x265 (3.5-2)\nVersion: 3.5-2+b1\n")])
        doc = self.root / "share/doc"
        self.assertEqual((self.root / "bin/migrate").read_bytes(), b"cli")
        self.assertIn("milku/docreader:0.9.1-f28011414e73 sha256:", (doc / "images.txt").read_text())
        self.assertEqual((doc / "docreader.env").read_text(),
                         "DOCREADER_VERSION=0.9.1\nDOCREADER_COMMIT_ID=f28011414e73\n")
        self.assertIn("libx265.so.199\tlibx265-199\t3.5-2+b1\tx265\t3.5-2\t",
                      (doc / "compat.tsv").read_text())
        self.assertEqual((doc / "compat/libx265-199/copyright").read_bytes(), b"notice")

    def test_wrong_image_commit_is_rejected(self):
        with self.assertRaises(ValueError):
            self.extract(commit="unknown")


if __name__ == "__main__":
    unittest.main()
