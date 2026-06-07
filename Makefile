BINARY := xui-seller
PKG    := ./cmd/xui-seller

.PHONY: build run tidy test lint sqlc web-build clean

build:
	go build -o $(BINARY) $(PKG)

run: build
	./$(BINARY) --mode=all

tidy:
	go mod tidy

test:
	go test ./...

lint:
	go vet ./...

# Regenerate sqlc query bindings. Requires sqlc installed:
#   go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
sqlc:
	sqlc generate

# Build the React SPA into web/dist (embedded by the Go binary in Phase 3).
web-build:
	cd web && npm ci && npm run build

clean:
	rm -f $(BINARY) $(BINARY).exe coverage.out
