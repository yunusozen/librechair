# syntax=docker/dockerfile:1
# LibreChair: one image for the web server and the background worker.

# 1. Frontend
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# 2. Backend (the built frontend is embedded into the binary)
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/librechair ./cmd/librechair \
 && mkdir -p /out/data/storage

# 3. Runtime: runs as a non-root user. poppler-utils measures camera-ready PDFs (margins, font sizes, fonts).
FROM debian:12-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates tzdata poppler-utils \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd -g 65532 nonroot && useradd -u 65532 -g 65532 -M -s /usr/sbin/nologin nonroot
COPY --from=build /out/librechair /usr/local/bin/librechair
COPY --from=build --chown=nonroot:nonroot /out/data /data
USER nonroot:nonroot
ENV APP_ENV=production \
    HTTP_ADDR=:8080 \
    STORAGE_DIR=/data/storage
VOLUME ["/data/storage"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 CMD ["librechair", "healthcheck"]
ENTRYPOINT ["librechair"]
CMD ["serve"]
