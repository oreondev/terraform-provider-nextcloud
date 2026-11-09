NEXTCLOUD_VERSION ?= 35
NEXTCLOUD_PORT ?= 8080
COMPOSE = NEXTCLOUD_VERSION=$(NEXTCLOUD_VERSION) NEXTCLOUD_PORT=$(NEXTCLOUD_PORT) docker compose -f hack/docker-compose.yml -p tfnc$(NEXTCLOUD_VERSION)

# Credentials of the test server in hack/docker-compose.yml.
export NEXTCLOUD_URL ?= http://127.0.0.1:$(NEXTCLOUD_PORT)
export NEXTCLOUD_USERNAME ?= admin
export NEXTCLOUD_PASSWORD ?= admin-test-password

LOCALBIN ?= $(CURDIR)/bin
GOLANGCI_LINT_VERSION ?= v2.13.1
GOLANGCI_LINT = $(LOCALBIN)/golangci-lint

.PHONY: build install test testacc testacc-up testacc-down lint lint-config fmt docs

build:
	go build ./...

install:
	go install .

test:
	go test ./... -count=1

testacc-up:
	$(COMPOSE) up -d --wait
	@echo "waiting for Nextcloud to install itself"
	@for i in $$(seq 1 120); do \
		curl -fsS $(NEXTCLOUD_URL)/status.php 2>/dev/null | grep -q '"installed":true' && exit 0; sleep 2; \
	done; echo "Nextcloud did not come up"; $(COMPOSE) logs nextcloud | tail -50; exit 1

testacc:
	TF_ACC=1 go test ./internal/provider/ -count=1 -v -timeout 30m $(TESTARGS)

testacc-down:
	$(COMPOSE) down -v

lint: $(GOLANGCI_LINT)
	"$(GOLANGCI_LINT)" run

lint-config: $(GOLANGCI_LINT)
	"$(GOLANGCI_LINT)" config verify

$(GOLANGCI_LINT):
	mkdir -p $(LOCALBIN)
	GOBIN=$(LOCALBIN) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

fmt:
	gofmt -s -w .

docs:
	go generate ./...
