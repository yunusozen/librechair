SHELL := /bin/bash
MODULES := identity conference submission review ai notification document
PG_BIN := /opt/homebrew/opt/postgresql@17/bin

.PHONY: gen gen-sql gen-api migrate run worker test vet check web-install web-dev web-build createadmin

gen: gen-sql gen-api

gen-sql:
	sqlc generate

gen-api:
	@for m in $(MODULES); do \
		go tool oapi-codegen -config api/oapi-codegen.yaml -package $$m -o internal/modules/$$m/api.gen.go api/$$m.yaml || exit 1; \
	done
	node web/scripts/merge-openapi.mjs $(addprefix api/,$(addsuffix .yaml,$(MODULES))) > api/openapi.gen.yaml
	cd web && npx openapi-typescript ../api/openapi.gen.yaml -o src/lib/api.gen.ts

migrate:
	go run ./cmd/librechair migrate

run:
	go run ./cmd/librechair serve

worker:
	go run ./cmd/librechair worker

createadmin:
	go run ./cmd/librechair createadmin

vet:
	go vet ./...

test:
	go test ./...

check: vet test
	cd web && npm run typecheck

web-install:
	cd web && npm install

web-dev:
	cd web && npm run dev

web-build:
	cd web && npm run build
