FROM node:22-alpine AS web-build
WORKDIR /web
COPY apps/web/package.json apps/web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY apps/web ./
RUN npm run build

FROM golang:1.22-alpine AS build
WORKDIR /src
RUN apk add --no-cache curl unzip
COPY go.mod ./
COPY go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY apps ./apps
COPY integrations ./integrations
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS=linux go build -o /out/edgebridge-controller ./apps/controller
RUN curl -fsSL https://github.com/rathole-org/rathole/releases/download/v0.5.0/rathole-x86_64-unknown-linux-gnu.zip -o /tmp/rathole.zip \
    && unzip -p /tmp/rathole.zip rathole > /out/rathole \
    && chmod +x /out/rathole \
    && rm -f /tmp/rathole.zip
FROM debian:bookworm-slim
WORKDIR /app
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates libssl3 \
    && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/edgebridge-controller /app/edgebridge-controller
COPY --from=build /out/rathole /usr/local/bin/rathole
COPY --from=web-build /web/dist /app/apps/web/public
EXPOSE 8080
ENTRYPOINT ["/app/edgebridge-controller"]
