BINARY := xui-seller
PKG    := ./cmd/xui-seller

.PHONY: build release run tidy test lint web-build web-test docker-build docker-up docker-logs clean

build:
	go build -o $(BINARY) $(PKG)

# Full artifact: SPA build embedded into the binary.
release: web-build build

run: build
	./$(BINARY) --mode=all

tidy:
	go mod tidy

test:
	go test ./...

lint:
	go vet ./...

# Build the React SPA into web/dist (embedded by the Go binary).
web-build:
	cd web && npm ci && npm run build

web-test:
	cd web && npm test

# Containerized deployment (see docker-compose.yml + Docs/DEPLOY.md).
docker-build:
	docker compose build

docker-up:
	docker compose up -d

docker-logs:
	docker compose logs -f app

clean:
	rm -f $(BINARY) $(BINARY).exe coverage.out
