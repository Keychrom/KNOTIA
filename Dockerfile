# syntax=docker/dockerfile:1

# ---- Web client (SvelteKit static build) ----
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
# Same-origin API calls: the Go server serves the built SPA and the API.
ENV VITE_API_BASE=""
RUN npm run build

# ---- KNOTIA server (Go, static binary) ----
FROM golang:1.26-alpine AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY server ./server
COPY adapters ./adapters
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/knotia ./server/cmd/knotia

# ---- Runtime ----
FROM alpine:3.21
RUN apk add --no-cache ca-certificates \
    && adduser -D -H -u 10001 knotia \
    && mkdir -p /data /app/web \
    && chown -R knotia:knotia /data /app

COPY --from=server /out/knotia /usr/local/bin/knotia
COPY --from=web /src/web/build /app/web

USER knotia
WORKDIR /data

ENV KNOTIA_LISTEN_ADDR=0.0.0.0:8787 \
    KNOTIA_WEB_DIR=/app/web \
    KNOTIA_KNP_KEY_FILE=/data/knp-key.json \
    KNOTIA_STATE_FILE=/data/state.json \
    KNOTIA_MEDIA_DIR=/data/media

EXPOSE 8787
VOLUME ["/data"]

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -q -O- http://127.0.0.1:8787/healthz >/dev/null 2>&1 || exit 1

ENTRYPOINT ["knotia"]
