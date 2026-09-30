FROM node:24-alpine AS frontend-build

WORKDIR /src/frontend

COPY frontend/package.json frontend/package-lock.json ./

RUN npm ci

COPY frontend ./

RUN npm run build

FROM golang:1.26.1-alpine AS server-build

WORKDIR /src

COPY go.mod go.sum ./
COPY vendor ./vendor
COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg

RUN CGO_ENABLED=0 GOOS=linux go build -mod=vendor -trimpath -ldflags="-s -w" -o /out/cafe-contigo ./cmd/server
RUN CGO_ENABLED=0 GOOS=linux go build -mod=vendor -trimpath -ldflags="-s -w" -o /out/cafe-asset-audit ./cmd/asset-audit

FROM golang:1.26.1-alpine AS migrator-build

RUN CGO_ENABLED=0 go install \
    -tags='no_azuresql no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb' \
    github.com/pressly/goose/v3/cmd/goose@v3.28.0

FROM alpine:3.22 AS migrator

COPY --from=migrator-build /go/bin/goose /usr/local/bin/goose
COPY db/migrations /migrations

ENV GOOSE_DRIVER=postgres GOOSE_MIGRATION_DIR=/migrations
USER 10001:10001
ENTRYPOINT ["goose"]
CMD ["up"]

FROM alpine:3.22

RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S -G app -h /app app \
    && mkdir -p /app/assets \
    && chown app:app /app/assets \
    && chmod 0700 /app/assets

WORKDIR /app

COPY --from=server-build --chown=app:app /out/cafe-contigo /app/cafe-contigo
COPY --from=server-build --chown=app:app /out/cafe-asset-audit /app/cafe-asset-audit
COPY --from=frontend-build --chown=app:app /src/frontend/dist /app/frontend/dist

USER app

EXPOSE 3000

ENTRYPOINT ["/app/cafe-contigo"]
