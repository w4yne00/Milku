"""Select application build outputs from a trusted amd64 docker save archive."""
import json
import re
import shutil
import sys
import tarfile
from pathlib import Path


def destination(service, name):
    if service == "frontend" and name.startswith("usr/share/nginx/html/"):
        return name.removeprefix("usr/share/nginx/")
    if service == "app":
        if name.startswith(("app/WeKnora", "app/config/", "app/migrations/", "app/dataset/samples/",
                            "app/LICENSE", "app/THIRD_PARTY_NOTICES", "app/licenses/")):
            return name
        if name.startswith("opt/weknora/browserskill/"):
            return name.removeprefix("opt/weknora/")
        if "/cppjieba/dict/" in name and name.endswith(".utf8"):
            return "dict/" + name.split("/cppjieba/dict/")[1]
        if name.startswith("home/appuser/.duckdb/extensions/"):
            return name.removeprefix("home/appuser/.")
    if service == "docreader":
        if name.startswith("app/docreader/") and "/tests/" not in name:
            return name.removeprefix("app/")
        if name.startswith("app/.venv/lib/python3.10/site-packages/"):
            return name.removeprefix("app/.venv/")
        if name.startswith(("usr/local/lib/python3.10/", "usr/local/lib/libpython3.10.so",
                            "usr/local/bin/python3.10")) and "/site-packages/" not in name:
            return name.removeprefix("usr/local/")
        if name == "usr/bin/grpc_health_probe":
            return "bin/grpc_health_probe"
        if name.startswith("root/.cache/ms-playwright/webkit-") and "/minibrowser-gtk/" not in name:
            return name.removeprefix("root/.cache/")
        # Bookworm WebKit and CPython use some older SONAMEs than Noble.
        if re.fullmatch(r"usr/lib/x86_64-linux-gnu/lib(jpeg\.so\.62|icu(uc|i18n|data)\.so\.72|"
                        r"webp\.so\.7|ffi\.so\.8|vpx\.so\.7|avif\.so\.15|dav1d\.so\.6|"
                        r"event-2\.1\.so\.7|x265\.so\.199|aom\.so\.3|yuv\.so\.0)(\.\d+)*", name):
            return "compat/" + Path(name).name


def extract(archive, root, tag):
    services = {"app", "frontend", "docreader"}
    with tarfile.open(archive) as images:
        for image in json.load(images.extractfile("manifest.json")):
            for service in sorted(services):
                if f"milku/{service}:{tag}" in image["RepoTags"]:
                    break
            else:
                continue
            if json.load(images.extractfile(image["Config"]))["architecture"] != "amd64":
                raise ValueError("Expected Linux amd64 build outputs")
            services.remove(service)
            print("Extracting", service, tag, flush=True)
            for layer in image["Layers"]:
                with tarfile.open(fileobj=images.extractfile(layer)) as files:
                    for entry in files:
                        if not (entry.isfile() or entry.issym()) or "__pycache__" in entry.name:
                            continue
                        dest = destination(service, entry.name)
                        if not dest or ".wh." in dest:
                            continue
                        path = root / dest
                        if not path.parent.resolve().is_relative_to(root):
                            raise ValueError(dest)
                        path.parent.mkdir(parents=True, exist_ok=True)
                        path.unlink(missing_ok=True)
                        if entry.issym():
                            if not (path.parent / entry.linkname).resolve().is_relative_to(root):
                                raise ValueError(entry.linkname)
                            path.symlink_to(entry.linkname)
                        else:
                            with path.open("wb") as out:
                                shutil.copyfileobj(files.extractfile(entry), out)
                            path.chmod(0o755 if entry.mode & 0o111 else 0o644)
    if services:
        raise ValueError(f"Missing {services} for {tag}")


if __name__ == "__main__":
    extract(sys.argv[1], Path(sys.argv[2]).resolve(), sys.argv[3])
