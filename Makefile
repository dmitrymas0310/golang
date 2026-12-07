ENV_FILE ?= .env
-include $(ENV_FILE)
export

GO ?= go
GOOSE ?= $(shell command -v goose 2>/dev/null || printf '%s/bin/goose' "$$(go env GOPATH)")
PROTOC ?= $(shell command -v protoc 2>/dev/null || printf '%s/bin/protoc' "$$(go env GOPATH)")
GO_TOOLS_BIN = $(shell $(GO) env GOPATH)/bin
COMPOSE = docker compose $(if $(wildcard $(ENV_FILE)),--env-file $(ENV_FILE),)
TEST_FLAGS ?=

.PHONY: build test migrate-up migrate-down compose-up compose-down logs proto
build:
	@mkdir -p bin
	cd financial-planner/ledger && CGO_ENABLED=0 $(GO) build -trimpath -ldflags="-s -w" -o ../../bin/ledger ./cmd/ledger
	cd financial-planner/gateway && CGO_ENABLED=0 $(GO) build -trimpath -ldflags="-s -w" -o ../../bin/gateway .

test:
	cd financial-planner/ledger && $(GO) test $(TEST_FLAGS) ./...
	cd financial-planner/gateway && $(GO) test $(TEST_FLAGS) ./...

migrate-up:
	@test -n "$$DATABASE_URL" || (echo 'Set DATABASE_URL in .env or environment'; exit 1)
	$(COMPOSE) up -d --wait db
	@$(GOOSE) -dir financial-planner/ledger/migrations postgres "$$DATABASE_URL" up

migrate-down:
	@test -n "$$DATABASE_URL" || (echo 'Set DATABASE_URL in .env or environment'; exit 1)
	@$(GOOSE) -dir financial-planner/ledger/migrations postgres "$$DATABASE_URL" down

compose-up: migrate-up
	$(COMPOSE) up -d --build --wait

compose-down:
	$(COMPOSE) down

logs:
	$(COMPOSE) logs -f gateway ledger db

proto:
	PATH="$(GO_TOOLS_BIN):$$PATH" $(PROTOC) -I ./proto \
		--go_out=./financial-planner/ledger --go_opt=paths=source_relative \
		--go_opt='Mledger/v1/ledger.proto=ledger/ledger/v1;ledgerv1' \
		--go-grpc_out=./financial-planner/ledger --go-grpc_opt=paths=source_relative \
		--go-grpc_opt='Mledger/v1/ledger.proto=ledger/ledger/v1;ledgerv1' \
		proto/ledger/v1/ledger.proto
	PATH="$(GO_TOOLS_BIN):$$PATH" $(PROTOC) -I ./proto \
		--go_out=./financial-planner/gateway --go_opt=paths=source_relative \
		--go_opt='Mledger/v1/ledger.proto=gateway/ledger/v1;ledgerv1' \
		--go-grpc_out=./financial-planner/gateway --go-grpc_opt=paths=source_relative \
		--go-grpc_opt='Mledger/v1/ledger.proto=gateway/ledger/v1;ledgerv1' \
		proto/ledger/v1/ledger.proto
