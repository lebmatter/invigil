BIN := invigil
STATIC := static templates schema.sql queries.sql config.sample.toml
STUFFBIN := $(shell go env GOPATH)/bin/stuffbin
VERSION := $(shell git describe --tags --always 2>/dev/null || echo dev)

.PHONY: build
build: $(STUFFBIN)
	CGO_ENABLED=0 go build -o $(BIN) -ldflags="-s -w -X 'main.version=$(VERSION)'" ./cmd/invigil
	$(STUFFBIN) -a stuff -in $(BIN) -out $(BIN) $(STATIC)

$(STUFFBIN):
	go install github.com/knadh/stuffbin/...@v1.3.0

# Finds typst in bin/ (make typst) before PATH.
.PHONY: run
run:
	PATH="$(CURDIR)/bin:$$PATH" go run ./cmd/invigil

# Typst, which draws certificates, into bin/: the release and checksum
# pinned in dev/fetch-typst.sh. The tests and `make run` look for it there.
.PHONY: typst
typst:
	sh dev/fetch-typst.sh bin

# Everything: the Go tests, then the browser tests.
.PHONY: test
test: test-unit test-e2e

# go vet and the Go tests. Needs the test PostgreSQL (see README, "Tests").
.PHONY: test-unit
test-unit:
	go vet ./...
	go test -race -cover ./...

# The Cypress end-to-end tests, against a throwaway server and database that
# the runner starts and removes (e2e/README.md). Needs Node and the same
# test PostgreSQL. Narrow a run with SPEC, e.g.
#   make test-e2e SPEC='cypress/e2e/auth*.cy.js'
E2E_PORT ?= 9100
E2E_RUNNER := e2e/.tmp/runner-$(E2E_PORT)

# The runner is built and then run as its own program (not `go run`), so it
# finds Node even where Go itself lives in a container.
.PHONY: $(E2E_RUNNER)
$(E2E_RUNNER):
	CGO_ENABLED=0 go build -o $(E2E_RUNNER) ./e2e/runner

.PHONY: test-e2e
test-e2e: $(E2E_RUNNER) typst
	./$(E2E_RUNNER) --port $(E2E_PORT) $(if $(SPEC),--spec '$(SPEC)') $(if $(BROWSER),--browser $(BROWSER))

# The Cypress app, for writing and debugging tests.
.PHONY: test-e2e-open
test-e2e-open: $(E2E_RUNNER)
	./$(E2E_RUNNER) --port $(E2E_PORT) --open

# Fails when internal/core or internal/auth drop below 80% statement coverage.
.PHONY: cover
cover:
	@for p in core auth; do \
		go test -race -coverprofile=coverage.out ./internal/$$p > /dev/null || exit 1; \
		pct=$$(go tool cover -func=coverage.out | awk '/^total:/ {sub("%","",$$3); print $$3}'); \
		echo "internal/$$p: $$pct%"; \
		awk -v p=$$pct 'BEGIN { exit (p < 80) ? 1 : 0 }' || { echo "coverage below 80% for internal/$$p"; exit 1; }; \
	done

# Builds the VitePress docs site in docs/ into docs/.vitepress/dist. The
# website repository (invigil-web) publishes it: make deploy-docs there.
.PHONY: docs
docs:
	cd docs && npm ci && npm run build

# Live preview of the docs while writing them.
.PHONY: docs-dev
docs-dev:
	cd docs && npm ci && npm run dev
