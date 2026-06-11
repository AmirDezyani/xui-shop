# syntax=docker/dockerfile:1
# Build context is the REPO ROOT:  docker build -f deploy/Dockerfile .
# (docker-compose.yml at the repo root does this for you.)

# --- Stage 1: dashboard SPA -------------------------------------------------
# Vite 7 needs Node ^20.19 || >=22.12; 24 matches the dev environment.
FROM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
# tsc --noEmit rides npm run build (locale parity is a compile check).
RUN npm run build

# --- Stage 2: Go binary with the SPA embedded -------------------------------
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# .dockerignore excludes the host's web/dist (committed placeholder
# included), so the go:embed in web/embed.go picks up ONLY the real
# stage-1 build copied here.
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags="-s -w -X main.version=${VERSION}" \
      -o /out/xui-seller ./cmd/xui-seller

# --- Stage 3: runtime --------------------------------------------------------
# alpine over distroless: busybox wget powers the compose healthcheck
# and operators get a shell for debugging; the pure-Go static binary
# only needs CA certs (TronGrid/Telegram/panel TLS) and tzdata.
FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S app && adduser -S -G app -H app \
 && mkdir -p /data && chown app:app /data
COPY --from=build /out/xui-seller /usr/local/bin/xui-seller
USER app
WORKDIR /data
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["xui-seller"]
CMD ["--mode=all"]
