"""Select application build outputs from a trusted amd64 docker save archive."""
from collections import defaultdict
from email import message_from_bytes
import hashlib
import json
import os
import re
import shutil
import sys
import tarfile
from pathlib import Path, PurePosixPath


def destination(service, name):
    if service == "frontend" and name.startswith("usr/share/nginx/html/"):
        return name.removeprefix("usr/share/nginx/")
    if service == "app":
        if name == "usr/local/bin/migrate":
            return "bin/migrate"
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


def checked_name(name):
    path = PurePosixPath(name)
    if path.is_absolute() or ".." in path.parts:
        raise ValueError(name)
    return str(path)


def merged_files(images, layers):
    # Resolve names before filtering. A hardlink may refer to an unselected file
    # or to contents that a later layer replaces under the original name.
    files = {}
    for layer in layers:
        changes = {}
        hidden = set()
        with tarfile.open(fileobj=images.extractfile(layer)) as archive:
            for entry in archive:
                name = checked_name(entry.name)
                parent, _, leaf = name.rpartition("/")
                if leaf == ".wh..wh..opq":
                    hidden.add(parent)
                elif leaf.startswith(".wh."):
                    hidden.add(name.removesuffix(leaf) + leaf[4:])
                else:
                    changes[name] = entry

        # Whiteouts hide lower layers only, irrespective of tar member order.
        hidden.update(name for name, entry in changes.items() if not entry.isdir())
        if "" in hidden:
            files.clear()
        for name in list(files):
            part = name
            while part:
                if part in hidden:
                    del files[name]
                    break
                part = part.rpartition("/")[0]
        for name, entry in changes.items():
            if entry.isdir():
                files.pop(name, None)
            else:
                files[name] = layer, entry
        for name, entry in changes.items():
            seen = set()
            while entry.islnk():
                target = checked_name(entry.linkname)
                if target not in files or target in seen:
                    raise ValueError(f"Invalid hardlink {name} -> {target}")
                seen.add(target)
                files[name] = files[target]
                _, entry = files[name]
    return files


def record_compat(root, metadata):
    doc = root / "share/doc"
    owners = {}
    for name, data in metadata.items():
        if name.endswith(".list"):
            package = checked_name(Path(name).stem.partition(":")[0])
            for path in data.decode().splitlines():
                if path.startswith("/usr/lib/x86_64-linux-gnu/"):
                    owners[path] = package
    packages = {}
    for block in metadata["var/lib/dpkg/status"].split(b"\n\n"):
        if not block:
            continue
        status = dict(message_from_bytes(block).items())
        packages[status["Package"]] = status
    with (doc / "compat.tsv").open("w") as out:
        print("file\tpackage\tversion\tsource\tsource_version\tsha256", file=out)
        for path in sorted((root / "compat").iterdir()):
            if path.is_symlink():
                continue
            package = owners["/usr/lib/x86_64-linux-gnu/" + path.name]
            status = packages[package]
            source, _, version = status.get("Source", package).partition(" (")
            notice = doc / "compat" / package / "copyright"
            notice.parent.mkdir(parents=True, exist_ok=True)
            notice.write_bytes(metadata[f"usr/share/doc/{package}/copyright"])
            with path.open("rb") as lib:
                digest = hashlib.file_digest(lib, "sha256").hexdigest()
            print(path.name, package, status["Version"], source, version.rstrip(")") or status["Version"],
                  digest, sep="\t", file=out)


def copy_files(images, layers, service, root):
    selected = defaultdict(list)
    for name, (layer, entry) in merged_files(images, layers).items():
        if "__pycache__" in name:
            continue
        dest = destination(service, name)
        if dest or (service == "docreader" and entry.isfile() and re.fullmatch(
                r"var/lib/dpkg/(status|info/[^/]+\.list)|usr/share/doc/[^/]+/copyright", name)):
            selected[layer].append((name, entry, dest))

    metadata = {}
    links = []
    for layer, members in selected.items():
        written = {}
        with tarfile.open(fileobj=images.extractfile(layer)) as archive:
            for name, entry, dest in sorted(members, key=lambda item: item[1].offset):
                if not dest:
                    metadata[name] = archive.extractfile(entry).read()
                    continue
                path = root / dest
                if (os.name == "nt" and "\\" in dest) or not path.parent.resolve().is_relative_to(root):
                    raise ValueError(dest)
                path.parent.mkdir(parents=True, exist_ok=True)
                if entry.issym():
                    target = Path(entry.linkname)
                    if target.is_absolute() or not (path.parent / target).resolve().is_relative_to(root):
                        raise ValueError(entry.linkname)
                    path.symlink_to(target)
                    links.append(path)
                elif entry in written:
                    path.hardlink_to(written[entry])
                elif entry.isfile():
                    with path.open("xb") as out:
                        shutil.copyfileobj(archive.extractfile(entry), out)
                    path.chmod(0o755 if entry.mode & 0o111 else 0o644)
                    written[entry] = path
                else:
                    raise ValueError(name)
    # A later symlink can change how an earlier target containing ".." resolves.
    for path in links:
        if not path.resolve().is_relative_to(root):
            raise ValueError(path)
    if service == "docreader" and (root / "compat").exists():
        record_compat(root, metadata)


def extract(archive, root, tag):
    services = {"app", "frontend", "docreader"}
    doc = root / "share/doc"
    doc.mkdir(parents=True, exist_ok=True)
    with tarfile.open(archive) as images, (doc / "images.txt").open("w") as log:
        for image in json.load(images.extractfile("manifest.json")):
            for service in sorted(services):
                if f"milku/{service}:{tag}" in image["RepoTags"]:
                    break
            else:
                continue
            raw = images.extractfile(image["Config"]).read()
            config = json.loads(raw)
            if config["architecture"] != "amd64" or config["os"] != "linux":
                raise ValueError("Expected Linux amd64 build outputs")
            print(f"milku/{service}:{tag} sha256:{hashlib.sha256(raw).hexdigest()}", file=log)
            if service == "docreader":
                env = dict(line.split("=", 1) for line in config["config"]["Env"])
                version, commit = env["DOCREADER_VERSION"], env["DOCREADER_COMMIT_ID"]
                if (f"{version}-{commit}" != tag or not re.fullmatch(r"[0-9][\w.+~-]*", version)
                        or not re.fullmatch(r"[0-9a-f]{12}", commit)):
                    raise ValueError("DocReader version or commit does not match the image tag")
                (doc / "docreader.env").write_text(
                    f"DOCREADER_VERSION={version}\nDOCREADER_COMMIT_ID={commit}\n")
            services.remove(service)
            print("Extracting", service, tag, flush=True)
            copy_files(images, image["Layers"], service, root)
    if services:
        raise ValueError(f"Missing {services} for {tag}")


if __name__ == "__main__":
    os.umask(0o022)
    extract(sys.argv[1], Path(sys.argv[2]).resolve(), sys.argv[3])
