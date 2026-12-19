#!/bin/bash
# Stage only the application and its private runtime, never a container filesystem.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
cd "${1:?provide the prepared build directory}"
root=$(mktemp -d "$PWD/package.XXXXXXXX")
echo "$root"
prefix=$root/opt/milku
mkdir -p "$prefix"/{lib,share,nginx} "$root/DEBIAN" "$root/usr/lib/systemd/system"
cp -a assets/. "$prefix/"
install -m 755 "$here/run.sh" "$prefix/run"
install -m 644 "$here/milku.service" "$root/usr/lib/systemd/system/"
install -m 755 "$here"/{postinst,prerm,postrm} "$root/DEBIAN/"
install -m 644 "$here/README.md" -D "$root/usr/share/doc/milku/README.md"
# Only the address of the packaged gRPC listener differs from the container.
grep -Fq '[::]:{CONFIG.grpc_port}' "$prefix/docreader/main.py"
sed -i 's/\[::\]:{CONFIG.grpc_port}/127.0.0.1:{CONFIG.grpc_port}/g' "$prefix/docreader/main.py"
ln -s python3.10 "$prefix/bin/python3"
ln -s python3.10 "$prefix/bin/python"
sed -i '/^export LD_LIBRARY_PATH=/s|"$|:/opt/milku/lib:/opt/milku/compat"|' \
    "$prefix"/ms-playwright/webkit-*/minibrowser-wpe/MiniBrowser

cd native/usr
cp -L bin/{redis-cli,redis-server,antiword,ffmpeg,ffprobe,qpdf} sbin/nginx "$prefix/bin/"
cp -a lib/postgresql "$prefix/lib/"
cp -a share/postgresql "$prefix/share/"
# PostgreSQL JIT is off. WebKit's software renderer needs its own LLVM library.
pg=$prefix/lib/postgresql/17
find "$pg/bin" -type f ! -name postgres ! -name initdb ! -name pg_isready ! -name psql -delete
find "$pg/lib" -depth \( -path "$pg/lib/bitcode*" -o -name 'llvmjit*' \) -delete
# Keep the host's glibc and dynamic loader. Store dependencies away from /usr/lib.
libs=lib/x86_64-linux-gnu
find "$libs" -maxdepth 1 -name '*.so*' ! -name 'ld-linux*' ! -name 'libLLVM*' \
    ! -name 'libc.so.*' ! -name 'libm.so.*' ! -name 'libmvec.so.*' \
    ! -name 'libpthread.so.*' ! -name 'libdl.so.*' ! -name 'librt.so.*' \
    ! -name 'libresolv.so.*' ! -name 'libnss_*.so.*' ! -name 'libutil.so.*' \
    ! -name 'libthread_db.so.*' ! -name 'libanl.so.*' ! -name 'libBrokenLocale.so.*' ! -name 'libuno*' \
    -exec cp -a -t "$prefix/lib" {} +
cp -a "$libs"/openblas-pthread/*.so* "$libs"/pulseaudio/libpulsecommon*.so "$prefix/lib/"
cp -L "$libs"/dri/swrast_dri.so "$libs"/libLLVM.so.20.1 "$prefix/lib/"
cp -a share/glvnd share/liblangtag "$prefix/share/"
mkdir -p "$prefix/lib/gio/modules"
cp "$libs/gio/modules/libgiognutls.so" "$prefix/lib/gio/modules/"
ln -s libx264.so.164 "$prefix/lib/libx264.so"
cp -L share/zoneinfo/UTC "$prefix/share/UTC"
cp -a lib/libreoffice "$prefix/lib/"
cp -a share/{libreoffice,antiword,fonts} "$prefix/share/"
cp -a ../etc/libreoffice "$prefix/"
lo=$prefix/lib/libreoffice
find "$prefix/libreoffice/registry" -type l -name '*.sample' -delete
ln -s ../lib/libreoffice/program/soffice "$prefix/bin/soffice"
ln -sfn .registry "$lo/share/registry"
ln -sfn ../../../../libreoffice/psprint.conf "$lo/share/psprint/psprint.conf"
unlink "$lo/share/prereg/bundled"
unlink "$lo/share/uno_packages/cache"
sed -i -e 's|/usr/lib/libreoffice|/opt/milku/lib/libreoffice|g' \
    -e 's|/etc/libreoffice/registry|/opt/milku/lib/libreoffice/share/.registry|g' \
    -e 's|/etc/libreoffice|/opt/milku/libreoffice|g' "$lo"/program/*rc
echo '<fontconfig><dir>/opt/milku/share/fonts</dir><cachedir>/var/lib/milku/.cache/fontconfig</cachedir></fontconfig>' > "$prefix/fonts.conf"
cp ../etc/nginx/mime.types "$prefix/nginx/"
cp "$repo"/frontend/nginx-api-proxy.conf "$prefix/nginx/api-proxy.conf"
# Keep the original SPA routes, upload limits, auth checks and streaming proxy.
{
    cat "$here/nginx.conf" "$repo/frontend/nginx-http.conf"
    sed -e 's/listen 80;/listen 127.0.0.1:8080;/' \
        -e 's|/usr/share/nginx/html|/opt/milku/html|g;s|/etc/nginx/|/opt/milku/nginx/|g' \
        -e 's|/var/log/nginx/access.log|/dev/null|g;s|/var/log/nginx/error.log|stderr|g' \
        -e 's/${MAX_FILE_SIZE}/51M/g;s/${MAX_SKILL_BUNDLE_SIZE}/257M/g' \
        -e 's/${APP_SCHEME}/http/g;s/${APP_HOST}/127.0.0.1/g;s/${APP_PORT}/18080/g' \
        "$repo/frontend/nginx.conf"
    echo '}'
} > "$prefix/nginx/nginx.conf"
echo 'window.__RUNTIME_CONFIG__ = {MAX_FILE_SIZE_MB:50,MAX_SKILL_BUNDLE_SIZE_MB:256,DEFAULT_LOCALE:"zh-CN",MCP_BASE_URL:""};' > "$prefix/html/config.js"
# Preserve upstream notices and record versions of the native build inputs.
mkdir -p "$prefix/share/doc"
cp --parents -L share/doc/*/copyright share/doc/postgresql-17-pg-search/LICENSE "$prefix"
cd ../..
sha256sum deps/*.deb pkgs/postgresql-17-pg-search*.deb > "$prefix/share/doc/packages.sha256"
version=$(tr -d '\r\n' < "$repo/VERSION")
size=$(du -sk "$prefix" | cut -f1)
cat > "$root/DEBIAN/control" <<EOF
Package: milku
Version: $version-1
Section: web
Priority: optional
Architecture: amd64
Depends: libc6 (>= 2.39), bash, passwd, util-linux
Installed-Size: $size
Maintainer: Milku <w4yne00@users.noreply.github.com>
Homepage: https://github.com/w4yne00/Milku
Description: Milku knowledge base server for Ubuntu 24.04 LTS
 Offline application, document reader, PostgreSQL, Redis and web server.
EOF
