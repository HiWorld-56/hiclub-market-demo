#!/usr/bin/env bash
set -euo pipefail
tag="${1:?需要正式tag}"
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo '生产只接受正式tag'; exit 1; }
ssh -o BatchMode=yes -p 56820 lo@183.129.178.205 bash -s -- "$tag" <<'REMOTE'
set -euo pipefail
tag="$1"
image="127.0.0.1:5000/hiclub-market-demo:$tag"
root="$HOME/deploy/product-market-demo"
test "$(curl -fsS --max-time 4 http://172.17.0.1:10088/whoami)" = prod
test -r "$root/secrets/config.json"
python3 - "$root/secrets/config.json" <<'PY'
import json,sys
c=json.load(open(sys.argv[1]))
assert c["marketUrl"]=="https://hiclub-http-api.mados.net"
assert c["publicUrl"]=="https://market-demo.mados.net/demo"
assert c["database"]=="/data/demo.db"
PY
docker pull "$image"
docker image inspect "$image" --format '{{.Id}}'
mkdir -p "$root/data"
chmod 700 "$root/data"
if docker container inspect hiclub-market-demo >/dev/null 2>&1; then docker rm -f hiclub-market-demo; fi
docker run -d --name hiclub-market-demo --restart unless-stopped --cap-drop ALL --security-opt no-new-privileges \
 --add-host hiclub-http-api.mados.net:172.17.0.1 \
 -p 172.17.0.1:19580:19580 \
 -v "$root/secrets:/run/demo:ro" \
 -v "$root/data:/data" \
 -v /etc/ssl/certs/ca-certificates.crt:/etc/ssl/certs/ca-certificates.crt:ro \
 "$image"
sleep 2
curl --fail --silent --show-error http://172.17.0.1:19580/demo/health
REMOTE
