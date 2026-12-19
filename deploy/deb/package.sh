#!/bin/bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(realpath "${1:?provide the prepared build directory}")
out=${2:?provide the output directory}
mkdir -p "$out"
root=$(bash "$here/stage.sh" "$work")
test -x "$root/opt/milku/app/WeKnora"
test -f "$root/opt/milku/html/index.html"
test -f "$root/opt/milku/docreader/proto/docreader_pb2.py"
test -f "$root/opt/milku/lib/postgresql/17/lib/pg_search.so"
test -z "$(find "$root" -xtype l -print -quit)"
file=milku_$(sed -n 's/^Version: //p' "$root/DEBIAN/control")_amd64.deb
dpkg-deb --root-owner-group -Zxz -z4 --threads-max=5 --build "$root" "$work/$file"
cp "$work/$file" "$out/"
cd "$out"
sha256sum "$file" | tee "$file.sha256"
