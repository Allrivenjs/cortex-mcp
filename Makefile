# Cortex — dev orchestration. `make` for help, `make dev` for the full stack.

# ---- config (override on the CLI: `make core CORTEX_OLLAMA=` to disable) ----
CORTEX_DSN     ?= postgres://cortex:cortex@127.0.0.1:5433/cortex?sslmode=disable
CORTEX_REDIS   ?= redis://127.0.0.1:6380
CORTEX_OLLAMA  ?= http://127.0.0.1:11434
CORTEX_TOKEN   ?= dev-token
CORTEX_ADDR    ?= 127.0.0.1:8742
CORTEX_TEST_DSN ?= $(CORTEX_DSN)

# CORTEX_DEV=1 makes the Core seed a dev org + token on startup (DB-backed auth).
CORE_ENV = CORTEX_DSN="$(CORTEX_DSN)" CORTEX_REDIS="$(CORTEX_REDIS)" \
           CORTEX_OLLAMA="$(CORTEX_OLLAMA)" CORTEX_TOKEN="$(CORTEX_TOKEN)" \
           CORTEX_ADDR="$(CORTEX_ADDR)" CORTEX_DEV=1

.DEFAULT_GOAL := help
.PHONY: help up down reset ps logs build core-build cli-build mcp-build dashboard-build \
        core mcp-http dashboard dev test smoke fmt clean prod prod-down prod-logs prod-ps

help: ## Show this help
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) \
	  | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

## ---- infra ----------------------------------------------------------------
# Compose interpolates the prod-only `core` service env even for dev commands,
# so pass a placeholder token; the core service stays off without --profile prod.
DC = CORTEX_TOKEN=- docker compose

up: ## Start Postgres + Redis + Ollama (pulls model on first run), wait healthy
	$(DC) up -d --wait

down: ## Stop containers (keep data)
	$(DC) down

reset: ## Stop containers AND wipe volumes (DB + model cache)
	$(DC) down -v

ps: ## Show container status
	$(DC) ps

logs: ## Tail container logs
	$(DC) logs -f

## ---- build ----------------------------------------------------------------
build: core-build cli-build mcp-build dashboard-build ## Build everything (Core, CLI, MCP, dashboard)

core-build: ## Build the Go Core binary -> bin/cortex-core
	cd core && go build -o ../bin/cortex-core ./cmd/server

cli-build: ## Build the CLI binary -> bin/cortex
	cd core && go build -o ../bin/cortex ./cmd/cortex

mcp-build: ## Install deps and compile the MCP server
	cd mcp && npm install && npm run build

dashboard-build: ## Install deps and build the Next.js dashboard
	cd dashboard && npm install && npm run build

## ---- run ------------------------------------------------------------------
core: ## Run the Go Core in the foreground (uses the env above)
	cd core && $(CORE_ENV) go run ./cmd/server

mcp-http: ## Run the MCP server over Streamable HTTP (:9000)
	cd mcp && CORTEX_SERVER=http://$(CORTEX_ADDR) CORTEX_TOKEN=$(CORTEX_TOKEN) \
	  CORTEX_PROJECT=cortex npm run start:http

dashboard: ## Run the dashboard in dev mode on :3742 (Core must be running)
	cd dashboard && CORTEX_CORE_URL=http://$(CORTEX_ADDR) npm run dev -- -p 3742

dev: up ## One command: bring the stack up, then run the Core (Ctrl-C to stop)
	@echo "stack healthy — starting Core on $(CORTEX_ADDR)"
	@$(MAKE) core

## ---- prod -----------------------------------------------------------------
prod: ## Clean production bring-up: fresh images + recreated containers, full stack incl. Core in Docker (requires CORTEX_TOKEN). Preserves data volumes.
	@test "$(CORTEX_TOKEN)" != "dev-token" || { echo "refusing to use the default token in prod — set CORTEX_TOKEN=<secret>"; exit 1; }
	docker compose --profile prod down --remove-orphans
	CORTEX_TOKEN="$(CORTEX_TOKEN)" docker compose --profile prod up -d --build --force-recreate --wait
	@echo "cortex up — Core on :8742 (token: hidden). Data volumes preserved; first run pulls the model."

# down/logs/ps never use the token, but compose interpolates it regardless —
# pass a placeholder so these work without exporting the real secret.
prod-down: ## Stop the prod stack (keep data)
	CORTEX_TOKEN=- docker compose --profile prod down

prod-logs: ## Tail the Core container logs
	CORTEX_TOKEN=- docker compose --profile prod logs -f core

prod-ps: ## Show prod stack status
	CORTEX_TOKEN=- docker compose --profile prod ps

## ---- verify ---------------------------------------------------------------
test: ## Go vet + tests (integration uses CORTEX_TEST_DSN) + MCP typecheck
	cd core && go vet ./... && CORTEX_TEST_DSN="$(CORTEX_TEST_DSN)" go test ./...
	cd mcp && npx tsc --noEmit

smoke: ## Run the MCP end-to-end smoke test (Core must be running)
	cd mcp && node scripts/e2e.mjs

fmt: ## gofmt the Go sources
	cd core && gofmt -w ./cmd ./internal

## ---- misc -----------------------------------------------------------------
clean: ## Remove built binaries
	rm -rf bin
