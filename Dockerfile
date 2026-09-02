FROM golang:1.26.1-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
COPY vendor ./vendor
COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg

RUN CGO_ENABLED=0 GOOS=linux go build -mod=vendor -trimpath -ldflags="-s -w" -o /out/cafe-contigo ./cmd/server

FROM alpine:3.22

RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S -G app -h /app app

WORKDIR /app

COPY --from=build --chown=app:app /out/cafe-contigo /app/cafe-contigo

USER app

EXPOSE 3000

ENTRYPOINT ["/app/cafe-contigo"]
