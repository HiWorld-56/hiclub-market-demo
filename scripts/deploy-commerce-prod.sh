#!/usr/bin/env bash
set -euo pipefail
tag="${1:?需要明确正式tag}"
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 1
ssh -o BatchMode=yes -p 56820 lo@183.129.178.205 bash -s -- "$tag" <<'REMOTE'
set -euo pipefail
tag="$1"
test "$(curl -fsS http://172.17.0.1:10088/whoami)" = prod
image="127.0.0.1:5000/hiclub-market-demo:$tag"
test -r "$HOME/deploy/market-commerce/secrets/config.json"
python3 - "$HOME/deploy/market-commerce/secrets/config.json" <<'PYCONFIG'
import json,sys
c=json.load(open(sys.argv[1]))
assert c["marketUrl"]=="https://hiclub-http-api.mados.net"
assert c["publicUrl"]=="https://market-demo.mados.net/commerce"
assert c["dataDir"]=="/data" and c["listen"]==":19581"
PYCONFIG
docker pull "$image"
docker image inspect "$image" --format '{{.Id}}'
mkdir -p "$HOME/deploy/market-commerce/data"
chmod 700 "$HOME/deploy/market-commerce/data"
docker rm -f market-commerce 2>/dev/null || true
docker run -d --name market-commerce --restart unless-stopped --cap-drop ALL --security-opt no-new-privileges \
 --add-host hiclub-http-api.mados.net:172.17.0.1 \
 -p 172.17.0.1:19581:19581 \
 -v "$HOME/deploy/market-commerce/secrets:/run/commerce:ro" \
 -v "$HOME/deploy/market-commerce/data:/data" \
 -v /etc/ssl/certs/ca-certificates.crt:/etc/ssl/certs/ca-certificates.crt:ro \
 "$image" -portal-config /run/commerce/config.json
curl --retry 5 --retry-connrefused --retry-delay 1 -fsS http://172.17.0.1:19581/commerce/health
REMOTE
