#!/bin/bash
set -euo pipefail
umask 022
export LC_ALL=C
here=$(cd "$(dirname "$0")" && pwd)
work=$(realpath "${1:?provide the prepared build directory}")
out=${2:?provide the output directory}
mkdir -p "$out"
root=$(bash "$here/stage.sh" "$work")
prefix=$root/opt/milku
test -x "$prefix/app/WeKnora"
test -x "$prefix/bin/migrate"
test -f "$prefix/html/index.html"
test -f "$prefix/docreader/proto/docreader_pb2.py"
test -f "$prefix/lib/postgresql/17/lib/pg_search.so"
test -s "$root/usr/share/doc/milku/copyright"
test -s "$prefix/share/doc/compat.tsv"
test -s "$prefix/share/doc/docreader.env"
test -s "$prefix/share/doc/postgresql-17-pg-search/LICENSE"
test -s "$prefix/share/doc/openjdk-17-jre-headless/copyright"
test -s "$prefix/browserskill/BrowserSkill-LICENSE"
test -x "$prefix/ms-playwright/webkit-2203/minibrowser-wpe/bin/MiniBrowser"
awk -F '\t' 'NF != 4 || !$3 || !$4 {print "Missing native source record:", $0; exit 1}' "$prefix/share/doc/native.tsv"
broken=$(find "$root" -xtype l -print -quit)
[[ -z $broken ]] || { echo "Broken package link: $broken" >&2; exit 1; }
(
    cd "$prefix"
    export LD_LIBRARY_PATH="$prefix/lib:$prefix/compat:$prefix/lib/libreoffice/program"
    bin/java -version
    bin/python3 -IB - <<'PY'
from importlib.metadata import version
import ssl
import sys

assert sys.version_info[:3] == (3, 10, 18)
assert version("rapidocr") == "3.10.0"
assert version("playwright") == "1.55.0"
assert ssl.create_default_context(cafile="share/ca-certificates.crt").cert_store_stats()["x509_ca"]
PY
    ldd lib/libproxy.so.1 lib/libreoffice/program/libsolverlo.so \
        lib/postgresql/17/lib/{pg_search,vector}.so bin/{nginx,redis-server,ffmpeg,qpdf} \
        lib/postgresql/17/bin/{postgres,psql} > "$work/ldd.log"
    if grep 'not found' "$work/ldd.log" >&2; then exit 1; fi
)
file=milku_$(sed -n 's/^Version: //p' "$root/DEBIAN/control")_amd64.deb
dpkg-deb --root-owner-group -Zxz -z4 --threads-max=5 --build "$root" "$work/$file"
cp "$work/$file" "$out/"
cd "$out"
sha256sum "$file" | tee "$file.sha256"
