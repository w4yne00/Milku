#!/bin/bash
# Run only in a fresh, network-disabled Docker test container (see README).
set -euo pipefail
pkg=milku_0.9.1-2_amd64.deb
[[ -f /.dockerenv && ! -d /run/systemd/system && ! -e /sys/class/net/eth0 ]]
if [[ $EUID == 0 ]]; then
    source /etc/os-release
    echo "$PRETTY_NAME $(dpkg --print-architecture)"
    for cmd in python3 postgres redis-server nginx docker java; do
        if command -v "$cmd"; then echo "Unexpected dependency: $cmd"; exit 1; fi
    done
    cd /packages
    sha256sum -c "$pkg.sha256"
    dpkg -i "$pkg"
    test "$(stat -c '%U:%G:%a' /etc/milku/milku.env)" = root:milku:640
    test -f /usr/share/liblangtag/common/supplemental/supplementalMetadata.xml
    runuser -u milku -- bash /tests/smoke.sh
    echo "Peak memory in bytes: $(cat /sys/fs/cgroup/memory.peak 2>/dev/null || echo unknown)"
    dpkg -r milku
    test ! -e /opt/milku/run
    test "$(readlink /usr/share/zoneinfo/UTC || :)" != /opt/milku/share/UTC
    test -z "$(find /usr/share/liblangtag -lname '/opt/milku/*' -print -quit)"
    test -s /etc/milku/milku.env
    test -s /var/lib/milku/postgres/PG_VERSION
    echo 'PASS: offline install, restart and removal with data retained'
    exit
fi

cd /opt/milku
set -a
source /etc/milku/milku.env
source share/doc/docreader.env
set +a
export PATH=$PWD/bin:$PWD/lib/postgresql/17/bin:$PATH
export LD_LIBRARY_PATH=$PWD/lib:$PWD/compat:$PWD/lib/libreoffice/program
export PYTHONDONTWRITEBYTECODE=1 FONTCONFIG_FILE=$PWD/fonts.conf
export PLAYWRIGHT_BROWSERS_PATH=$PWD/ms-playwright PLAYWRIGHT_SKIP_VALIDATE_HOST_REQUIREMENTS=1
export __EGL_VENDOR_LIBRARY_DIRS=$PWD/share/glvnd/egl_vendor.d
export LIBGL_DRIVERS_PATH=$PWD/lib LIBGL_ALWAYS_SOFTWARE=1
export TEST_PASSWORD="Milku-7$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')"
before=$(sha256sum /etc/milku/milku.env)
for cycle in first restart; do
    echo "Starting $cycle"
    env -i PATH=/usr/bin:/bin /opt/milku/run > "$HOME/$cycle.log" 2>&1 &
    pid=$!
    trap 'tail -25 "$HOME/$cycle.log" >&2; kill -TERM "$pid" 2>/dev/null || :' EXIT
    for ((i=0; i<150; i++)); do
        kill -0 "$pid"
        if (echo >/dev/tcp/127.0.0.1/8080) 2>/dev/null; then break; fi
        sleep 1
    done
    test "$(REDISCLI_AUTH=$REDIS_PASSWORD redis-cli -p 16379 ping)" = PONG
    if grep -E 'Failed to sync sequence|Database migration failed|permission denied' "$HOME/$cycle.log"; then exit 1; fi
    sql=(psql -XAt -h 127.0.0.1 -p 15432 -U postgres -d WeKnora)
    PGPASSWORD=$DB_PASSWORD "${sql[@]}" -c 'select extname,extversion from pg_extension; select * from schema_migrations'
    latest=$(printf '%s\n' app/migrations/versioned/*.up.sql | awk -F'[/_]' '{print $4+0}' | sort -n | tail -1)
    test "$(PGPASSWORD=$DB_PASSWORD "${sql[@]}" -c 'select version from schema_migrations where not dirty')" = "$latest"
    test "$(PGPASSWORD=$DB_PASSWORD "${sql[@]}" -c "select not rolsuper from pg_roles where rolname='milku_app'")" = t
    test "$(PGPASSWORD=$DB_PASSWORD "${sql[@]}" -c "select count(*) > 0 from pg_stat_activity where usename='milku_app'")" = t
    test "$(PGPASSWORD=$DB_PASSWORD "${sql[@]}" -c "select count(*) from pg_extension where extname in ('pg_search','pg_trgm','vector')")" = 3
    timeout 120 python3 -u - "$cycle" "$pid" <<'PY'
import json, os, subprocess, sys, tempfile
from pathlib import Path
from urllib.request import Request, urlopen

import grpc
from docreader.proto import docreader_pb2, docreader_pb2_grpc

ports = set()
for table in ('tcp', 'tcp6'):
    for row in Path('/proc/net', table).read_text().splitlines()[1:]:
        cols = row.split()
        if cols[3] == '0A':
            addr, port = cols[1].split(':')
            assert addr in ('0100007F', '0000000000000000FFFF00000100007F', '00000000000000000000000001000000'), addr
            ports.add(int(port, 16))
assert {8080, 18080, 50051, 15432, 16379} <= ports, ports
print('Loopback only', sorted(ports))
parent = sys.argv[2]
children = Path(f'/proc/{parent}/task/{parent}/children').read_text().split()
assert len(children) == 5
for pid in children:
    cmd = Path(f'/proc/{pid}/cmdline').read_bytes()
    if cmd.startswith(b'./WeKnora\0'):
        continue
    keys = {line.split(b'=')[0] for line in Path(f'/proc/{pid}/environ').read_bytes().split(b'\0')}
    assert not keys.intersection({b'JWT_SECRET', b'SYSTEM_AES_KEY', b'SYSTEM_SIGNING_KEY', b'DB_PASSWORD', b'REDIS_PASSWORD'})
    if b'docreader.main' in cmd:
        assert b'GRPC_AUTH_TOKEN' in keys
    else:
        assert b'GRPC_AUTH_TOKEN' not in keys

def check_page(path):
    with urlopen('http://127.0.0.1:' + path, timeout=10) as response:
        assert response.status == 200
        if path == '8080/':
            assert "img-src 'self' data: blob:" in response.headers['Content-Security-Policy']
        return response.read()

assert b'html' in check_page('8080/').lower()
assert json.loads(check_page('18080/health'))['status'] == 'ok'
account = dict(email='offline@example.invalid', username='milku', password=os.environ['TEST_PASSWORD'])
for method in (['register', 'login'] if sys.argv[1] == 'first' else ['login']):
    req = Request('http://127.0.0.1:8080/api/v1/auth/' + method,
                  data=json.dumps(account).encode(), headers={'Content-Type': 'application/json'})
    with urlopen(req, timeout=10) as response:
        data = json.load(response)
        assert data['success']
        print(method, response.status)
        if method == 'login':
            marker = Path.home() / 'test-user'
            if sys.argv[1] == 'first':
                marker.write_text(str(data['user']['id']))
            assert marker.read_text() == str(data['user']['id'])

if sys.argv[1] == 'first':
    with tempfile.TemporaryDirectory() as work:
        Path(work, 'probe.txt').write_text('Milku document 307')
        conversion = subprocess.run(['soffice', '--headless', '--convert-to', 'docx', 'probe.txt'],
                                    cwd=work, check=True, timeout=25, stderr=subprocess.PIPE)
        assert b'Unable to read the xml file' not in conversion.stderr, conversion.stderr[:300]
        if conversion.stderr:
            print(conversion.stderr.decode(errors='replace').strip()[:300])
        doc = docreader_pb2_grpc.DocReaderStub(grpc.insecure_channel('127.0.0.1:50051'))
        auth = [('authorization', 'Bearer ' + os.environ['GRPC_AUTH_TOKEN'])]
        info = doc.GetInfo(docreader_pb2.GetInfoRequest(), timeout=5, metadata=auth)
        assert info.version == os.environ['DOCREADER_VERSION'] and info.commit_id == os.environ['DOCREADER_COMMIT_ID']
        req = docreader_pb2.ReadRequest(file_content=Path(work, 'probe.docx').read_bytes(),
                                        file_name='probe.docx', file_type='docx')
        result = doc.Read(req, timeout=20, metadata=auth)
        assert 'Milku document 307' in result.markdown_content, result.error
        print('DOCX conversion and authenticated gRPC parse OK')
        subprocess.run(['soffice', '--headless', '--convert-to', 'pdf', 'probe.txt'],
                       cwd=work, check=True, timeout=25)
        req = docreader_pb2.ReadRequest(file_content=Path(work, 'probe.pdf').read_bytes(),
                                        file_name='probe.pdf', file_type='pdf',
                                        config=docreader_pb2.ReadConfig(parser_engine='opendataloader'))
        result = doc.Read(req, timeout=40, metadata=auth)
        assert 'Milku document 307' in result.markdown_content, result.error
        print('OpenDataLoader PDF parse OK')
    from playwright.sync_api import sync_playwright
    with sync_playwright() as pw:
        browser = pw.webkit.launch()
        page = browser.new_page()
        page.set_content('<p>Milku</p>')
        assert page.inner_text('p') == 'Milku'
        browser.close()
        print('WebKit offline render OK')
    for cmd in (['qpdf', '--version'], ['ffmpeg', '-version']):
        subprocess.run(cmd, check=True, stdout=subprocess.DEVNULL)
PY
    kill -TERM "$pid"
    wait "$pid"
    trap - EXIT
    test "$before" = "$(sha256sum /etc/milku/milku.env)"
done
python3 /tests/test-supervision.py >"$HOME/supervision.log" 2>&1 || { tail -15 "$HOME/supervision.log"; exit 1; }
tail -1 "$HOME/supervision.log"
