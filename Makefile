BACKEND  := backend
FRONTEND := frontend
COMPOSE  := docker compose -f $(BACKEND)/docker-compose.yml
GOOSE    := go run github.com/pressly/goose/v3/cmd/goose@latest

# The Go service reads config straight from the environment, so export
# backend/.env into the shell before running anything that needs it.
LOAD_ENV := set -a && . ./.env && set +a

.PHONY: help setup env reset install dev dev-tunnel dev-backend dev-frontend db-up db-down migrate migrate-down seed admin sqlc build lint typecheck test e2e

help: ## Show available targets
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

setup: ## First-time setup: .env files with generated secrets, deps, database, seed
	@./scripts/setup.sh

env: ## Only create/fill the .env files (never overwrites values you've set)
	@./scripts/setup.sh --env-only

reset: ## Wipe the local database and seed fresh demo data (asks first; FORCE=1 to skip)
	@./scripts/setup.sh --reset

install: ## Install backend and frontend dependencies
	cd $(BACKEND) && go mod download
	cd $(FRONTEND) && npm install

dev: ## Run backend and frontend together (Ctrl-C stops both)
	@$(MAKE) -j2 --no-print-directory dev-backend dev-frontend

dev-tunnel: ## Like dev, behind an ngrok tunnel so Stripe webhooks reach you (NGROK_DOMAIN=... for a fixed URL)
	@./scripts/dev-tunnel.sh

dev-backend: db-up ## Start Postgres and the Go API with live reload (air)
	cd $(BACKEND) && $(LOAD_ENV) && PUBLIC_WEBHOOK_BASE_URL=$${TUNNEL_URL:-$$PUBLIC_WEBHOOK_BASE_URL} air

dev-frontend: ## Start the Next.js dev server
	cd $(FRONTEND) && npm run dev

db-up: ## Start Postgres in Docker
	$(COMPOSE) up -d

db-down: ## Stop Postgres
	$(COMPOSE) down

migrate: ## Apply database migrations
	cd $(BACKEND) && $(LOAD_ENV) && $(GOOSE) -dir internal/db/migrations postgres "$$DATABASE_URL" up

migrate-down: ## Roll back the last migration
	cd $(BACKEND) && $(LOAD_ENV) && $(GOOSE) -dir internal/db/migrations postgres "$$DATABASE_URL" down

seed: ## Seed the database
	cd $(BACKEND) && $(LOAD_ENV) && go run ./cmd/seed

admin: ## Create a platform admin (make admin EMAIL=you@example.com NAME="Your Name")
	@test -n "$(EMAIL)" -a -n "$(NAME)" || { echo 'usage: make admin EMAIL=you@example.com NAME="Your Name"'; exit 1; }
	@cd $(BACKEND) && $(LOAD_ENV) && { stty -echo; trap 'stty echo' EXIT; printf 'Password (min 12 characters): '; read -r pw; stty echo; echo; printf '%s\n' "$$pw" | go run ./cmd/admin create --email "$(EMAIL)" --name "$(NAME)"; }

sqlc: ## Regenerate Go code from SQL queries
	cd $(BACKEND) && sqlc generate

build: ## Build both apps
	cd $(BACKEND) && go build -o bin/api ./cmd/api
	cd $(FRONTEND) && npm run build

lint: ## Lint both apps
	cd $(BACKEND) && go vet ./...
	cd $(FRONTEND) && npm run lint

typecheck: ## Typecheck the frontend
	cd $(FRONTEND) && npm run typecheck

# Two test runs at once each need their own: make test TEST_DB=ecommerce_test_2
TEST_DB ?= ecommerce_test

test: ## Run backend tests on a fresh test database (dev data is never touched)
	@case "$(TEST_DB)" in *_test*) ;; *) echo "TEST_DB must contain _test, so a dev database is never wiped"; exit 1;; esac
	$(COMPOSE) up -d --wait postgres >/dev/null
	$(COMPOSE) exec -T postgres psql -q -U postgres -c "DROP DATABASE IF EXISTS $(TEST_DB) WITH (FORCE)" -c "CREATE DATABASE $(TEST_DB)"
	cd $(BACKEND) && export DATABASE_URL="postgres://postgres:postgres@localhost:5432/$(TEST_DB)?sslmode=disable" && \
		$(GOOSE) -dir internal/db/migrations postgres "$$DATABASE_URL" up >/dev/null && go test ./...

e2e: ## Browser tests on a throwaway database (stop `make dev` first)
	@./scripts/e2e.sh
