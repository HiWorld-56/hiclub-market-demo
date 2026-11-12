#!/usr/bin/env bash
set -euo pipefail
tag="${1:?需要明确版本tag}"
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-dev[0-9]+)?$ ]] || { echo '开发验证只接受明确的版本tag'; exit 1; }
ssh -o BatchMode=yes lo@192.168.1.65 bash -s -- "$tag" <<'REMOTE'
set -euo pipefail
tag="$1"
image="127.0.0.1:5000/hiclub-market-demo:$tag"
test -r "$HOME/deploy/.secrets/hiclub-market-demo/config.json"
test "$(python3 -c 'import json,pathlib;print(json.loads((pathlib.Path.home()/"deploy/.secrets/hiclub-market-demo/config.json").read_text())["marketUrl"])')" = https://hiclub-http-api.hi.lan
docker pull "$image"
docker image inspect "$image" --format '{{.Id}}'
docker rm -f hiclub-market-demo 2>/dev/null || true
docker run -d --name hiclub-market-demo --restart unless-stopped --cap-drop ALL --security-opt no-new-privileges \
 -p 172.17.0.1:19580:19580 \
 -v "$HOME/deploy/.secrets/hiclub-market-demo:/run/demo:ro" \
 -v "$HOME/deploy/product-market-demo/data:/data" \
 -v /etc/ssl/certs/ca-certificates.crt:/etc/ssl/certs/ca-certificates.crt:ro \
 "$image"
REMOTE
