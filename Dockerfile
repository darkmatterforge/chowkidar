# The pages
FROM cgr.dev/chainguard/node:latest-dev AS pages
USER root
WORKDIR /src
COPY ui/package.json ui/package-lock.json ./
RUN npm ci
COPY ui/ ./
RUN npm run check && npm run build

# The program, with the pages inside it
FROM cgr.dev/chainguard/go:latest AS program
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY ui/embed.go ./ui/
COPY --from=pages /src/dist ./ui/dist
ARG TARGETARCH
ARG APP_VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags "-s -w -X main.version=${APP_VERSION}" -o /out/chowkidar ./cmd/chowkidar

# What runs. The tools are for people's own scripts.
FROM cgr.dev/chainguard/wolfi-base:latest
RUN apk upgrade --no-cache && \
    apk add --no-cache ca-certificates dumb-init bash curl jq docker-cli && \
    mkdir -p /config/data /config/logs /config/scripts
ARG APP_VERSION=dev
LABEL org.opencontainers.image.version="${APP_VERSION}"
COPY --from=program /out/chowkidar /app/chowkidar
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD curl -fsS "http://localhost:${APP_PORT:-8080}/api/health" || exit 1
VOLUME ["/config"]
ENTRYPOINT ["/usr/bin/dumb-init", "--"]
CMD ["/app/chowkidar"]
