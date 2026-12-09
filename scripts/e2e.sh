#!/usr/bin/env bash
# Browser tests on a throwaway stack: a fresh ecommerce_e2e database (dev data
# is never touched), the API with the fake payment provider, and a production
# build of the frontend on :3100. Extra arguments go to `playwright test`.
#
# Stop `make dev` first: the fake payment page is served from localhost:8080,
# so the test API needs that port.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$(pwd)

if lsof -iTCP:8080 -sTCP:LISTEN >/dev/null 2>&1; then
	echo "Port 8080 is in use. Stop \`make dev\` first (the fake payment page needs it)."
	exit 1
fi

compose="docker compose -f backend/docker-compose.yml"
$compose up -d --wait postgres >/dev/null

db=ecommerce_e2e
$compose exec -T postgres psql -q -U postgres -c "DROP DATABASE IF EXISTS $db WITH (FORCE)" -c "CREATE DATABASE $db"

# Secrets and settings from the dev env, then everything that must differ.
set -a
. backend/.env
set +a
export DATABASE_URL="postgres://postgres:postgres@localhost:5432/$db?sslmode=disable"
export HTTP_ADDR=:8080 PAYMENT_PROVIDERS=fake PUBLIC_WEBHOOK_BASE_URL= APP_ENV=development

logs=$(mktemp -d)
pids=()
cleanup() {
	for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done
	echo "Logs: $logs"
}
trap cleanup EXIT

(cd backend &&
	go run github.com/pressly/goose/v3/cmd/goose@latest -dir internal/db/migrations postgres "$DATABASE_URL" up >"$logs/migrate.log" 2>&1 &&
	go run ./cmd/seed >"$logs/seed.log" 2>&1)

# The seed prints each branch's id, then its storefront key (only on a fresh
# database, which this always is).
branch_id=$(grep -o 'branch ready: Grocery Stratford ([^)]*)' "$logs/seed.log" | sed 's/.*(\(.*\))/\1/')
key=$(grep -A1 'branch ready: Grocery Stratford' "$logs/seed.log" | grep -o 'shown once): .*' | cut -d' ' -f3)
[ -n "$branch_id" ] && [ -n "$key" ] || { echo "Couldn't read the branch from the seed:"; cat "$logs/seed.log"; exit 1; }

(cd backend && go build -o "$logs/api" ./cmd/api)
"$logs/api" >"$logs/api.log" 2>&1 &
pids+=($!)

export BASE_URL=http://localhost:8080/ BRANCH_ID="$branch_id" STOREFRONT_KEY="$key"
cd frontend
npx next build >"$logs/build.log" 2>&1 || { tail -30 "$logs/build.log"; exit 1; }
npx next start -p 3100 >"$logs/web.log" 2>&1 &
pids+=($!)

for _ in $(seq 1 60); do
	curl -sf http://localhost:8080/healthz >/dev/null && curl -sf -o /dev/null http://localhost:3100/ && break
	sleep 1
done

E2E_BASE_URL=http://localhost:3100 E2E_BRANCH_ID="$branch_id" npx playwright test "$@"
