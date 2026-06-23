# Cortex — dev orchestration. `make` for help, `make dev` for the full stack.

# ---- config (override on the CLI: `make core CORTEX_OLLAMA=` to disable) ----
CORTEX_DSN     ?= postgres://cortex:cortex@127.0.0.1:5433/cortex?sslmode=disable
CORTEX_REDIS   ?= redis://127.0.0.1:6380
CORTEX_OLLAMA  ?= http://127.0.0.1:11434
CORTEX_TOKEN   ?= dev-token
CORTEX_ADDR    ?= 127.0.0.1:8742
CORTEX_TEST_DSN ?= $(CORTEX_DSN)

CORE_ENV = CORTEX_DSN="$(CORTEX_DSN)" CORTEX_REDIS="$(CORTEX_REDIS)" \
           CORTEX_OLLAMA="$(CORTEX_OLLAMA)" CORTEX_TOKEN="$(CORTEX_TOKEN)" \
           CORTEX_ADDR="$(CORTEX_ADDR)"

.DEFAULT_GOAL := help
.PHONY: help up down reset ps logs build core-build cli-build mcp-build \
        core mcp-http dev test smoke fmt clean

help: ## Show this help
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) \
	  | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

## ---- infra ----------------------------------------------------------------
up: ## Start Postgres + Redis + Ollama (pulls model on first run), wait healthy
	docker compose up -d --wait

down: ## Stop containers (keep data)
	docker compose down

reset: ## Stop containers AND wipe volumes (DB + model cache)
	docker compose down -v

ps: ## Show container status
	docker compose ps

logs: ## Tail container logs
	docker compose logs -f

## ---- build ----------------------------------------------------------------
build: core-build cli-build mcp-build ## Build everything (Core, CLI, MCP)

core-build: ## Build the Go Core binary -> bin/cortex-core
	cd core && go build -o ../bin/cortex-core ./cmd/server

cli-build: ## Build the CLI binary -> bin/cortex
	cd core && go build -o ../bin/cortex ./cmd/cortex

mcp-build: ## Install deps and compile the MCP server
	cd mcp && npm install && npm run build

## ---- run ------------------------------------------------------------------
core: ## Run the Go Core in the foreground (uses the env above)
	cd core && $(CORE_ENV) go run ./cmd/server

mcp-http: ## Run the MCP server over Streamable HTTP (:9000)
	cd mcp && CORTEX_SERVER=http://$(CORTEX_ADDR) CORTEX_TOKEN=$(CORTEX_TOKEN) \
	  CORTEX_PROJECT=cortex npm run start:http

dev: up ## One command: bring the stack up, then run the Core (Ctrl-C to stop)
	@echo "stack healthy — starting Core on $(CORTEX_ADDR)"
	@$(MAKE) core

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
