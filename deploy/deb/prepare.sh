#!/bin/bash
# Download to a private apt cache. Do not install or update host packages.
set -euo pipefail
umask 022
export LC_ALL=C
here=$(cd "$(dirname "$0")" && pwd)
cd "${1:?provide an empty work directory}"
mkdir -p lists/partial deps/partial pkgs native
touch empty
export APT_CONFIG="$PWD/apt.conf"
cat > "$APT_CONFIG" <<EOF
Dir::Etc::sourcelist "$PWD/ubuntu.list";
Dir::Etc::sourceparts "-";
Dir::State::Lists "$PWD/lists";
Dir::State::status "$PWD/empty";
Dir::Cache::archives "$PWD/deps";
Acquire::Languages "none";
EOF
curl -fsSL --retry 3 https://www.postgresql.org/media/keys/ACCC4CF8.asc -o pgdg.asc
gpg --show-keys --with-colons pgdg.asc | grep -q 'B97B0AFCAA1A47F044F244A07FCC7D46ACCC4CF8'
for suite in noble noble-updates noble-security; do
    echo "deb [signed-by=/usr/share/keyrings/ubuntu-archive-keyring.gpg] https://mirrors.tuna.tsinghua.edu.cn/ubuntu $suite main universe"
done > ubuntu.list
echo "deb [signed-by=$PWD/pgdg.asc] https://apt.postgresql.org/pub/repos/apt noble-pgdg main" >> ubuntu.list
apt-get update
apt-get --no-install-recommends --download-only -y install \
    nginx redis-server postgresql-17 postgresql-client-17 \
    postgresql-17-pgvector=0.8.7-2.pgdg24.04+1 libopenblas0-pthread \
    libreoffice-writer-nogui libreoffice-calc-nogui libreoffice-impress-nogui \
    fonts-wqy-zenhei antiword fonts-dejavu-core libgl1 libglib2.0-0t64 libjpeg-turbo8 \
    libffi8 libbz2-1.0 liblzma5 libsqlite3-0 libreadline8t64 libgomp1 libnss3 \
    libdbus-glib-1-2 libxinerama1 libsm6 libexpat1 libgdbm-compat4t64 libuuid1 libncursesw6 \
    libxcb1 libcrypt1 libgstreamer1.0-0 libgstreamer-plugins-base1.0-0 libgtk-3-0t64 \
    libatomic1 libtiff6 libwebpdemux2 libavif16 libxslt1.1 libfontconfig1 libharfbuzz-icu0 \
    libwoff1 libopus0 libevent-2.1-7t64 libsecret-1-0 libmanette-0.2-0 libenchant-2-2 \
    libhyphen0 libnotify4 libegl1 libgles2 libsoup-3.0-0 liblcms2-2 libxtst6 ffmpeg qpdf \
    libzstd1 libgdbm6t64 libsharpyuv0 libgstreamer-plugins-bad1.0-0 \
    libgstreamer-plugins-good1.0-0 libvpx9 libgdk-pixbuf-2.0-0 libx264-164 openssl \
    ca-certificates libgraphene-1.0-0 libwayland-server0 openjdk-17-jre-headless
search=postgresql-17-pg-search_0.25.11-1PARADEDB-noble_amd64.deb
curl -fsSL --retry 3 "https://github.com/paradedb/paradedb/releases/download/v0.25.11/$search" -o "pkgs/$search"
echo "94115981342103331904768cd9c7bdadb4ea2329ae7c0a6df61695e30e26e8f4  pkgs/$search" | sha256sum -c -
# Compare the entire dependency set, including transitive additions and removals.
sha256sum deps/*.deb "pkgs/$search" > packages.sha256
diff -u "$here/native.sha256" packages.sha256
for package in deps/*.deb "pkgs/$search"; do
    dpkg-deb -x "$package" native
done
