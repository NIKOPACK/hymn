SHELL := /bin/bash

.PHONY: tools-check install gen gen-api gen-sql gen-check lint test web-build build verify dev-server dev-web up down smoke-compose coder-template-push

tools-check:
	@missing=0; \
	for cmd in go pnpm sqlc golangci-lint; do \
		if ! command -v $$cmd >/dev/null 2>&1; then \
			echo "Missing required tool: $$cmd"; \
			missing=1; \
		fi; \
	done; \
	if [ $$missing -ne 0 ]; then \
		echo "Install missing tools (macOS): brew install go pnpm sqlc golangci-lint"; \
		exit 1; \
	fi

install:
	pnpm install

gen-api:
	cd apps/server && go tool oapi-codegen -config internal/api/oapi-codegen.yaml ../../contracts/openapi.yaml
	pnpm --filter @hymn/web gen:api

gen-sql:
	cd apps/server && sqlc generate

gen: gen-api gen-sql

gen-check: gen
	git diff --exit-code -- apps/server/internal/api apps/server/internal/store/sqlcdb apps/web/src/api

lint:
	cd apps/server && golangci-lint run ./...
	pnpm --filter @hymn/web lint
	pnpm --filter @hymn/web typecheck

test:
	cd apps/server && go test ./...
	pnpm --filter @hymn/web test

web-build:
	pnpm --filter @hymn/web build
	touch apps/server/internal/webui/dist/.gitkeep

build: web-build
	mkdir -p bin
	cd apps/server && go build -o ../../bin/hymn ./cmd/hymn

verify: tools-check gen-check lint test build

dev-server:
	cd apps/server && go run ./cmd/hymn

dev-web:
	pnpm --filter @hymn/web dev

up:
	docker compose -f deploy/docker-compose.yml --env-file .env up -d

down:
	docker compose -f deploy/docker-compose.yml --env-file .env down

coder-template-push:
	./deploy/coder/push-template.sh

smoke-compose:
	./scripts/smoke-compose.sh
