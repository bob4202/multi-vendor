#!/usr/bin/env bash
# Starts an ngrok tunnel to the API, then `make dev` with PUBLIC_WEBHOOK_BASE_URL
# pointing at the tunnel. Ctrl-C stops everything.
#
# Set NGROK_DOMAIN in backend/.env (your free static domain from the ngrok
# dashboard) so the URL stays the same between runs: a shop's webhook URL is registered with
# Stripe when its account is connected, so a new random URL breaks it.
set -euo pipefail
cd "$(dirname "$0")/.."

command -v ngrok >/dev/null || { echo "ngrok not found: brew install ngrok"; exit 1; }

port="${HTTP_PORT:-8080}"
NGROK_DOMAIN="${NGROK_DOMAIN:-$(grep -E '^NGROK_DOMAIN=' backend/.env 2>/dev/null | cut -d= -f2- || true)}"
args=(http "$port" --log=stdout --log-level=warn)
[ -n "${NGROK_DOMAIN:-}" ] && args+=(--url="$NGROK_DOMAIN")

ngrok "${args[@]}" >/tmp/ngrok-dev.log 2>&1 &
ngrok_pid=$!
trap 'kill $ngrok_pid 2>/dev/null' EXIT

# ngrok's local API reports the public URL once the tunnel is up.
url=""
for _ in $(seq 1 30); do
	url=$(curl -s http://127.0.0.1:4040/api/tunnels | grep -o '"public_url":"https://[^"]*' | head -1 | cut -d'"' -f4 || true)
	[ -n "$url" ] && break
	kill -0 $ngrok_pid 2>/dev/null || { echo "ngrok exited:"; cat /tmp/ngrok-dev.log; exit 1; }
	sleep 0.5
done
[ -n "$url" ] || { echo "ngrok tunnel did not come up:"; cat /tmp/ngrok-dev.log; exit 1; }

echo "Tunnel: $url -> localhost:$port   (inspect requests at http://127.0.0.1:4040)"
TUNNEL_URL="$url" make dev
