# ── Build stage ──────────────────────────────────────────────────────────────
FROM golang:1.22-alpine AS builder

RUN apk add --no-cache ca-certificates

WORKDIR /build

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build \
        -ldflags="-s -w" \
        -trimpath \
        -o qwen-proxy ./cmd/qwen-proxy

# ── Runtime stage ─────────────────────────────────────────────────────────────
FROM scratch

# TLS root certificates (needed for HTTPS calls to Qwen APIs)
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/

# Single binary
COPY --from=builder /build/qwen-proxy /qwen-proxy

# SQLite data lives in a volume; DATA_DIR points here at runtime
VOLUME ["/data"]
ENV DATA_DIR=/data

EXPOSE 8080

ENTRYPOINT ["/qwen-proxy"]
