#!/bin/bash
# Stage only the application and its private runtime, never a container filesystem.
set -euo pipefail
umask 022
export LC_ALL=C
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
cd "${1:?provide the prepared build directory}"
root=$(mktemp -d "$PWD/package.XXXXXXXX")
chmod 755 "$root"
echo "$root"
prefix=$root/opt/milku
mkdir -p "$prefix"/{lib,share,nginx} "$root/DEBIAN" "$root/usr/lib/systemd/system"
cp -a assets/. "$prefix/"
chmod -R a+rX "$prefix"
mkdir -p "$prefix/share/doc"
(cd assets && find . -type f -print0 | sort -z | xargs -0 -r sha256sum) > "$prefix/share/doc/assets.sha256"
install -m 755 "$here/run.sh" "$prefix/run"
install -m 644 "$here/supervise.py" "$prefix/"
install -m 644 "$here/milku.service" "$root/usr/lib/systemd/system/"
install -m 755 "$here"/{postinst,prerm,postrm} "$root/DEBIAN/"
install -m 644 "$here/README.md" -D "$root/usr/share/doc/milku/README.md"
install -m 644 "$here/README.md" "$prefix/share/doc/"
# Verify the wheel's three local models and keep even a late cache miss offline.
ocr=$prefix/lib/python3.10/site-packages/rapidocr
(cd "$ocr" && sha256sum --quiet -c "$here/rapidocr.sha256") >&2
install -m 644 "$here/rapidocr.sha256" "$prefix/share/"
install -m 644 "$here/rapidocr_offline.py" "$ocr/utils/download_file.py"
(
    cd "$prefix"
    test -s duckdb/extensions/*/*/excel.duckdb_extension
    test -s duckdb/extensions/*/*/spatial.duckdb_extension
    sha256sum duckdb/extensions/*/*/*.duckdb_extension > share/duckdb.sha256
)
# This headless runtime does not support Tk or NIS.
find "$prefix/lib/python3.10/lib-dynload" \( -name '_tkinter.*.so' -o -name 'nis.*.so' \) -delete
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
cp "$libs"/libproxy/libpxbackend-1.0.so lib/lp_solve/liblpsolve55.so "$prefix/lib/"
cp -L "$libs"/dri/swrast_dri.so "$libs"/libLLVM.so.20.1 "$prefix/lib/"
cp -a share/glvnd share/liblangtag "$prefix/share/"
mkdir -p "$prefix/lib/gio/modules"
cp "$libs/gio/modules/libgiognutls.so" "$prefix/lib/gio/modules/"
ln -s libx264.so.164 "$prefix/lib/libx264.so"
cp -L share/zoneinfo/UTC "$prefix/share/UTC"
# dpkg-deb -x does not run the system CA or Java post-install hooks.
cat share/ca-certificates/mozilla/*.crt > "$prefix/share/ca-certificates.crt"
jre=$prefix/lib/jvm/java-17-openjdk-amd64
mkdir -p "$prefix/lib/jvm"
cp -a lib/jvm/java-17-openjdk-amd64 "$jre"
ln -s ../lib/jvm/java-17-openjdk-amd64/bin/java "$prefix/bin/java"
while read -r link; do
    cp --remove-destination "..$(readlink "$link")" "$link"
done < <(find "$jre" -type l -lname '/etc/java-17-openjdk/*')
unlink "$jre/lib/security/cacerts"
for cert in share/ca-certificates/mozilla/*.crt; do
    LC_ALL=C.UTF-8 LD_LIBRARY_PATH="$prefix/lib" "$jre/bin/keytool" -importcert -noprompt -nowarn \
        -storetype JKS -storepass changeit -keystore "$jre/lib/security/cacerts" \
        -alias "${cert##*/}" -file "$cert" > "$jre/keytool.log" 2>&1 ||
        { cat "$jre/keytool.log" >&2; exit 1; }
done
unlink "$jre/keytool.log"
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
        -e "/add_header Referrer-Policy/a\\        add_header Content-Security-Policy \"img-src 'self' data: blob:\" always;" \
        "$repo/frontend/nginx.conf"
    echo '}'
} > "$prefix/nginx/nginx.conf"
# Only an administrator-configured HTTPS origin can change the forwarded scheme.
for conf in nginx api-proxy; do
    sed 's/X-Forwarded-Proto $scheme;/X-Forwarded-Proto https;/g;s|/api-proxy.conf;|/api-proxy-https.conf;|g' \
        "$prefix/nginx/$conf.conf" > "$prefix/nginx/$conf-https.conf"
done
echo 'window.__RUNTIME_CONFIG__ = {MAX_FILE_SIZE_MB:50,MAX_SKILL_BUNDLE_SIZE_MB:256,DEFAULT_LOCALE:"zh-CN",MCP_BASE_URL:""};' > "$prefix/html/config.js"
# Preserve upstream notices and record versions of the native build inputs.
cp --parents -L share/doc/*/copyright share/doc/postgresql-17-pg-search/LICENSE "$prefix"
cd ../..
sha256sum deps/*.deb pkgs/postgresql-17-pg-search*.deb > "$prefix/share/doc/packages.sha256"
diff -u "$here/native.sha256" "$prefix/share/doc/packages.sha256" >&2
{
    printf 'package\tversion\tsource\tsource_version\n'
    for package in deps/*.deb pkgs/postgresql-17-pg-search*.deb; do
        dpkg-deb -W --showformat='${Package}\t${Version}\t${source:Package}\t${source:Version}\n' "$package"
    done
} > "$prefix/share/doc/native.tsv"
cat "$here/copyright" "$prefix/app/LICENSE" > "$prefix/share/doc/copyright"
install -m 644 "$prefix/share/doc/copyright" "$root/usr/share/doc/milku/"
version=$(tr -d '\r\n' < "$repo/VERSION")
size=$(du -sk "$prefix" | cut -f1)
cat > "$root/DEBIAN/control" <<EOF
Package: milku
Version: $version-2
Section: web
Priority: optional
Architecture: amd64
Depends: libc6 (>= 2.39), bash, passwd, util-linux, init-system-helpers
Installed-Size: $size
Maintainer: Milku <w4yne00@users.noreply.github.com>
Homepage: https://github.com/w4yne00/Milku
Description: Milku knowledge base server for Ubuntu 24.04 LTS
 Offline application, document reader, PostgreSQL, Redis and web server.
EOF
