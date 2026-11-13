#!/usr/bin/env bash
set -euo pipefail
tag="${1:?需要明确开发tag}"
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+-dev[0-9]+$ ]] || exit 1
ssh -o BatchMode=yes lo@192.168.1.65 bash -s -- "$tag" <<'REMOTE'
set -euo pipefail
tag="$1"
test "$(curl -fsS http://172.17.0.1:10088/whoami)" = dev
image="127.0.0.1:5000/hiclub-market-demo:$tag"
test -r "$HOME/deploy/.secrets/market-commerce-dev/config.json"
docker pull "$image"
docker image inspect "$image" --format '{{.Id}}'
mkdir -p "$HOME/deploy/market-commerce-dev/data"
chmod 700 "$HOME/deploy/market-commerce-dev/data"
docker rm -f market-commerce-dev 2>/dev/null || true
docker run -d --name market-commerce-dev --restart unless-stopped --cap-drop ALL --security-opt no-new-privileges \
 -p 172.17.0.1:19581:19581 \
 -v "$HOME/deploy/.secrets/market-commerce-dev:/run/commerce:ro" \
 -v "$HOME/deploy/market-commerce-dev/data:/data" \
 -v /etc/ssl/certs/ca-certificates.crt:/etc/ssl/certs/ca-certificates.crt:ro \
 "$image" -portal-config /run/commerce/config.json
REMOTE
