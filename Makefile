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

.PHONY: run
run:
	go run ./cmd/invigil

.PHONY: test
test:
	go vet ./...
	go test -race -cover ./...

# Fails when internal/core or internal/auth drop below 80% statement coverage.
.PHONY: cover
cover:
	@for p in core auth; do \
		go test -race -coverprofile=coverage.out ./internal/$$p > /dev/null || exit 1; \
		pct=$$(go tool cover -func=coverage.out | awk '/^total:/ {sub("%","",$$3); print $$3}'); \
		echo "internal/$$p: $$pct%"; \
		awk -v p=$$pct 'BEGIN { exit (p < 80) ? 1 : 0 }' || { echo "coverage below 80% for internal/$$p"; exit 1; }; \
	done
