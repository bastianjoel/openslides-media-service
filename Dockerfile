ARG CONTEXT=prod

FROM golang:1.27.4-alpine AS base

## Setup
ARG CONTEXT
WORKDIR /app/openslides-media-service
ENV APP_CONTEXT=${CONTEXT}

## Install
COPY go.mod go.sum ./
RUN go mod download

COPY cmd cmd
COPY pkg pkg

# Build the service in a separate stage.
FROM base AS builder

RUN go build -o openslides-media-service ./cmd/mediad/main.go

# Development Image
FROM base AS dev

RUN ["go", "install", "github.com/githubnemo/CompileDaemon@v1.4.0"]

EXPOSE 9006

HEALTHCHECK CMD wget --spider -q http://localhost:9006/system/media/health || exit 1

CMD CompileDaemon -log-prefix=false -build="go build -o openslides-media-service ./cmd/mediad/main.go" -command="./openslides-media-service"

# Testing Image
FROM dev AS tests

COPY dev/container-tests.sh ./dev/container-tests.sh

RUN apk add --no-cache \
    build-base \
    docker && \
    go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest && \
    chmod +x dev/container-tests.sh

STOPSIGNAL SIGKILL

#prepare production image
FROM alpine:3 AS pre-prod

## Setup
ARG CONTEXT
ENV APP_CONTEXT=prod

LABEL org.opencontainers.image.title="OpenSlides Media Service"
LABEL org.opencontainers.image.description="Service for OpenSlides which delivers media files."
LABEL org.opencontainers.image.licenses="MIT"
LABEL org.opencontainers.image.source="https://github.com/OpenSlides/openslides-media-service"

EXPOSE 9006

CMD ["/openslides-media-service"]

HEALTHCHECK CMD wget --spider -q http://localhost:9006/system/media/health || exit 1

#finalize prod build
FROM pre-prod AS prod

COPY --from=builder /app/openslides-media-service/openslides-media-service /
