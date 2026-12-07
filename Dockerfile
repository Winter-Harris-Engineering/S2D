# syntax=docker/dockerfile:1.7
FROM --platform=$BUILDPLATFORM node:24-alpine AS web-build
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM node:24-alpine AS web-production-deps
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --omit=dev --ignore-scripts --no-audit --no-fund

FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine AS go-source
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/

FROM go-source AS go-build
ARG S2D_BUILD_VERSION
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w ${S2D_BUILD_VERSION:+-X s2d/internal/core.Version=$S2D_BUILD_VERSION}" -o /out/s2d-server ./cmd/s2d-server

FROM go-source AS notices
RUN apk add --no-cache python3
COPY --from=web-production-deps /src/web/ ./web/
COPY scripts/third-party-notices.py ./scripts/
RUN python3 scripts/third-party-notices.py --output /out/THIRD_PARTY_NOTICES.txt

FROM alpine:3.24
RUN apk upgrade --no-cache \
    && apk add --no-cache ca-certificates \
    && addgroup -S s2d \
    && adduser -S -G s2d -h /app s2d \
    && mkdir -p /app/web /data \
    && chown -R s2d:s2d /app /data
COPY --from=go-build /out/s2d-server /usr/local/bin/s2d-server
COPY --from=web-build /src/web/dist /app/web
COPY LICENSE /usr/share/doc/s2d/LICENSE
COPY --from=notices /out/THIRD_PARTY_NOTICES.txt /usr/share/doc/s2d/THIRD_PARTY_NOTICES.txt
# The browser receives the bundled web dependencies, so serve their notices too.
COPY --from=notices /out/THIRD_PARTY_NOTICES.txt /app/web/THIRD_PARTY_NOTICES.txt
USER s2d
WORKDIR /app
ENV S2D_ADDRESS=:8080 \
    S2D_DATABASE_PATH=/data/s2d.db \
    S2D_WEB_DIR=/app/web \
    S2D_SECURE_COOKIES=true \
    S2D_AUTH_ATTEMPTS_PER_MINUTE=20
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 CMD wget -q -O - http://127.0.0.1:8080/api/v1/ready >/dev/null || exit 1
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["s2d-server"]
