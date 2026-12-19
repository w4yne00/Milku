#!/bin/bash
# Run all services as the unprivileged milku user, including without systemd.
set -euo pipefail
umask 077
export HOME=/var/lib/milku LANG=C.UTF-8
cd "$HOME"
exec 9>run.lock
flock -n 9 || { echo 'Milku is already running.' >&2; exit 1; }
base=/opt/milku
export PATH="$base/bin:$base/lib/postgresql/17/bin:/usr/bin:/bin"
export LD_LIBRARY_PATH="$base/lib:$base/compat:$base/lib/libreoffice/program"
export OPENBLAS_NUM_THREADS=1
mkdir -p files redis tmp .cache
if [[ ! -e .duckdb ]]; then ln -s "$base/duckdb" .duckdb; fi
set -a
source /etc/milku/milku.env
set +a
: "${DB_PASSWORD:?}" "${REDIS_PASSWORD:?}" "${SYSTEM_AES_KEY:?}" "${JWT_SECRET:?}" "${SYSTEM_SIGNING_KEY:?}"
export DB_HOST=127.0.0.1 DB_PORT=15432 DB_USER=postgres DB_NAME=WeKnora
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

children=()
shutdown() {
    trap - EXIT TERM INT
    for pid in "${children[@]}"; do kill -TERM "$pid" 2>/dev/null || :; done
    if [[ -n ${db:-} ]]; then kill -INT "$db" 2>/dev/null || :; fi
    wait || :
}
trap shutdown EXIT
trap 'exit 0' TERM INT
ready() {
    local pid=$1; shift
    for ((i=0; i<120; i++)); do
        kill -0 "$pid" 2>/dev/null || break
        if "$@" >/dev/null 2>&1; then return; fi
        sleep 1
    done
    echo "Milku startup failed at $1" >&2
    return 1
}

if [[ ! -e postgres/PG_VERSION ]]; then
    initdb -D postgres -U "$DB_USER" -A scram-sha-256 --pwfile=<(printf '%s\n' "$DB_PASSWORD") \
        --encoding=UTF8 --locale=C.UTF-8
fi
postgres -D "$HOME/postgres" -h "$DB_HOST" -p "$DB_PORT" -k "$HOME/tmp" \
    -c shared_preload_libraries=pg_search -c jit=off -c timezone=GMT -c log_timezone=GMT &
db=$!
ready "$db" pg_isready -h "$HOME/tmp" -p "$DB_PORT" -U "$DB_USER" -d postgres
PGPASSWORD=$DB_PASSWORD psql -X -v ON_ERROR_STOP=1 -h "$HOME/tmp" -p "$DB_PORT" -U "$DB_USER" -d postgres <<'SQL'
SELECT 'CREATE DATABASE "WeKnora"' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='WeKnora') \gexec
SQL
redis-server - <<EOF &
bind 127.0.0.1
port 16379
dir $HOME/redis
appendonly yes
requirepass $REDIS_PASSWORD
EOF
children+=("$!")
REDISCLI_AUTH=$REDIS_PASSWORD ready "$!" redis-cli -h 127.0.0.1 -p 16379 ping
cd "$base"
python3 -m docreader.main &
children+=("$!")
ready "$!" grpc_health_probe -addr="$DOCREADER_ADDR"
cd "$base/app"
./WeKnora &
children+=("$!")
ready "$!" python3 -c 'import urllib.request; urllib.request.urlopen("http://127.0.0.1:18080/health", timeout=2)'
nginx -p "$HOME/" -c "$base/nginx/nginx.conf" -e stderr -g 'daemon off;' &
children+=("$!")
wait -n || :
echo 'A Milku process exited. Stopping the other services.' >&2
exit 1
