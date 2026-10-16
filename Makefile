# Raccourcis de développement : `make` ou `make help` liste les cibles.
# Les vérifications reprennent celles de la CI (.github/workflows/ci.yml).

FRONTEND := apps/frontend
COMPOSE_DEV := docker compose -f compose.dev.yaml
# Go installé hors du système (~/.local/go) est pris en compte s'il existe.
export PATH := $(HOME)/.local/go/bin:$(PATH)

.DEFAULT_GOAL := help
.PHONY: help install dev down logs territoires sources import \
	fmt fmt-check vet lint typecheck test test-back test-front e2e check images

help: ## Liste les cibles
	@grep -hE '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "} {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

install: ## Installe les dépendances (Go et frontend)
	go mod download
	cd $(FRONTEND) && pnpm install --frozen-lockfile

# ---- Stack de développement -----------------------------------------------

dev: ## Lance la stack de dev (http://localhost:8000)
	$(COMPOSE_DEV) up --build

down: ## Arrête la stack de dev
	$(COMPOSE_DEV) down

logs: ## Suit les journaux de la stack de dev
	$(COMPOSE_DEV) logs -f

territoires: ## Charge les territoires IGN (base vide)
	$(COMPOSE_DEV) exec api /app/worker territoires

sources: ## Liste les sources importables
	$(COMPOSE_DEV) exec api /app/worker sources

import: ## Importe une source : make import SOURCE=odre-registre-production [FORCE=1]
	@test -n "$(SOURCE)" || (echo "SOURCE manquant (voir make sources)" && exit 1)
	$(COMPOSE_DEV) exec api /app/worker import $(if $(FORCE),--force) $(SOURCE)

# ---- Qualité ----------------------------------------------------------------

fmt: ## Formate le code Go
	gofmt -w .

fmt-check: ## Vérifie le formatage Go
	@test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)

vet: ## go vet
	go vet ./...

lint: ## ESLint du frontend
	cd $(FRONTEND) && pnpm lint

typecheck: ## TypeScript strict
	cd $(FRONTEND) && pnpm typecheck

test-back: ## Tests backend (PostGIS via testcontainers, Docker requis)
	go test ./...

test-front: ## Tests Vitest des modules purs
	cd $(FRONTEND) && pnpm test

e2e: ## Tests Playwright sur le build de production
	cd $(FRONTEND) && pnpm test:e2e

test: test-back test-front e2e ## Toutes les suites de tests

check: fmt-check vet lint typecheck test ## Tout ce que vérifie la CI (hors images)

images: ## Construit les images Docker (api et frontend)
	docker build --target api -t atlas-api:local .
	docker build --target frontend -t atlas-frontend:local .
