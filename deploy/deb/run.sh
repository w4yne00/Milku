#!/bin/bash
# Run all services as the unprivileged milku user, including without systemd.
set -euo pipefail
umask 077
fail() { echo "Milku: $*" >&2; exit 78; }
config=/etc/milku/milku.env
[[ ! -L $config && -f $config && $(stat -c '%U:%G:%a:%h' "$config") == root:milku:640:1 ]] ||
    fail "Expected $config root:milku 0640"
keys=(JWT_SECRET SYSTEM_SIGNING_KEY DB_PASSWORD REDIS_PASSWORD GRPC_AUTH_TOKEN)
unset SYSTEM_AES_KEY "${keys[@]}"
set -a
source "$config" || fail "Invalid $config"
source /opt/milku/share/doc/docreader.env
set +a
[[ ${SYSTEM_AES_KEY:-} =~ ^[0-9a-fA-F]{32}$ ]] || fail "Invalid SYSTEM_AES_KEY"
for key in "${keys[@]}"; do
    [[ ${!key:-} =~ ^[0-9a-fA-F]{64}$ ]] || fail "Invalid $key"
done
if [[ ${1:-} == --check-env ]]; then exit 0; fi

export HOME=/var/lib/milku LANG=C.UTF-8
cd "$HOME"
exec 9>run.lock
flock -n 9 || { echo 'Milku is already running.' >&2; exit 1; }
base=/opt/milku
export PATH="$base/bin:$base/lib/postgresql/17/bin:/usr/bin:/bin"
export LD_LIBRARY_PATH="$base/lib:$base/compat:$base/lib/libreoffice/program"
export OPENBLAS_NUM_THREADS=1
export JAVA_HOME="$base/lib/jvm/java-17-openjdk-amd64"
export SSL_CERT_FILE="$base/share/ca-certificates.crt"
if [[ -e /etc/milku/ca-certificates.crt ]]; then
    export SSL_CERT_FILE=/etc/milku/ca-certificates.crt
    [[ -r $SSL_CERT_FILE && -s $SSL_CERT_FILE ]] || fail "Unreadable CA bundle"
fi
export REQUESTS_CA_BUNDLE="$SSL_CERT_FILE" CURL_CA_BUNDLE="$SSL_CERT_FILE" NODE_EXTRA_CA_CERTS="$SSL_CERT_FILE"
(cd "$base/lib/python3.10/site-packages/rapidocr" && sha256sum --quiet -c "$base/share/rapidocr.sha256") ||
    fail "RapidOCR model missing or corrupt"
(cd "$base" && sha256sum --quiet -c share/duckdb.sha256) || fail "DuckDB extension missing or corrupt"
mkdir -p files redis tmp .cache
if [[ ! -e .duckdb ]]; then ln -s "$base/duckdb" .duckdb; fi
export DB_HOST=127.0.0.1 DB_PORT=15432 DB_USER=milku_app DB_NAME=WeKnora
export AUTO_RECOVER_DIRTY=false
export DB_DRIVER=postgres RETRIEVE_DRIVER=postgres AUTO_MIGRATE=true
export REDIS_ADDR=127.0.0.1:16379 REDIS_DB=0 STREAM_MANAGER_TYPE=redis
export SERVER_HOST=127.0.0.1 SERVER_PORT=18080 GIN_MODE=release LOG_LEVEL=info
export DOCREADER_ADDR=127.0.0.1:50051 DOCREADER_TRANSPORT=grpc
export DOCREADER_IMAGE_OUTPUT_DIR=/tmp/docreader
export STORAGE_TYPE=local LOCAL_STORAGE_BASE_DIR="$HOME/files"
export SSRF_DNS_WHITELIST_ONLY=true DUCKDB_SKIP_EXTENSION_LOAD=1
export JIEBA_DICT_DIR="$base/dict" PLAYWRIGHT_BROWSERS_PATH="$base/ms-playwright"
export BROWSERSKILL_BINARY="$base/browserskill/bsk"
export BROWSERSKILL_EXTENSION_PATH="$base/browserskill/browser-skill-weknora-0.4.1.zip"
export FONTCONFIG_FILE="$base/fonts.conf" ANTIWORDHOME="$base/share/antiword"
export PYTHONDONTWRITEBYTECODE=1
# Playwright's ldconfig check cannot see the libraries in our private prefix.
export PLAYWRIGHT_SKIP_VALIDATE_HOST_REQUIREMENTS=1
export __EGL_VENDOR_LIBRARY_DIRS="$base/share/glvnd/egl_vendor.d"
export LIBGL_DRIVERS_PATH="$base/lib" LIBGL_ALWAYS_SOFTWARE=1
export GIO_EXTRA_MODULES="$base/lib/gio/modules"

exec "$base/bin/python3" -IB "$base/supervise.py"
