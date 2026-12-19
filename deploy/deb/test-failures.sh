#!/bin/bash
# Only in a disposable offline container, after dpkg -i and before the first start.
set -euo pipefail
cd /var/lib/milku
[[ $EUID == 0 && -f /.dockerenv && ! -e postgres && $(ls /sys/class/net) == lo ]]
config=/etc/milku/milku.env
launch=(runuser -u milku -- env -i PATH=/usr/bin:/bin /opt/milku/run)
cp -p "$config" /root/test.env
reject() {
    local status=0
    timeout 60 "${launch[@]}" >/tmp/start.log 2>&1 || status=$?
    if [[ $status != 78 ]] || ! grep -q "$1" /tmp/start.log; then
        echo "Expected startup rejection for $1, got $status" >&2
        exit 1
    fi
}
sed -i '/^GRPC_AUTH_TOKEN=/d' "$config"
reject GRPC_AUTH_TOKEN
cp -p /root/test.env "$config"
sed -i 's/^SYSTEM_AES_KEY=.*/SYSTEM_AES_KEY=short/' "$config"
reject SYSTEM_AES_KEY
cp -p /root/test.env "$config"
test ! -e postgres
model=/opt/milku/lib/python3.10/site-packages/rapidocr/models/PP-OCRv6_det_small.onnx
ocr() {
    (cd /opt/milku && runuser -u milku -- env LD_LIBRARY_PATH="$PWD/lib:$PWD/compat" \
        OPENBLAS_NUM_THREADS=1 bin/python3 -B - "$1" <<'PY'
import sys
from unittest.mock import patch

import numpy as np
from docreader.parser.image_preprocess import _engine

with patch("socket.getaddrinfo") as dns, patch("socket.socket.connect") as connect:
    try:
        _engine()(np.full((96, 300, 3), 255, dtype=np.uint8), use_cls=True)
    except Exception as error:
        assert sys.argv[1] == "reject" and "Downloads disabled" in str(error), error
    else:
        assert sys.argv[1] == "accept"
    dns.assert_not_called()
    connect.assert_not_called()
PY
    )
}
ocr accept
mv "$model" "$model.saved"
reject RapidOCR
ocr reject
printf 'corrupt' > "$model"
reject RapidOCR
ocr reject
mv "$model.saved" "$model"

# A failed migration must not reach the web server, even on the next start.
sql=(/opt/milku/app/migrations/versioned/*.up.sql)
last=${sql[-1]}
cp "$last" /root/last.sql
printf '\nSELECT 1/0;\n' >>"$last"
reject 'division by zero'
cp /root/last.sql "$last"
reject 'Dirty database version'
test ! -e nginx.pid
echo 'PASS: invalid settings, offline OCR with intact/missing/corrupt model, migration failure and dirty restart'
