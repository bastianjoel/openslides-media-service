ARG CONTEXT=prod

FROM php:8.4-fpm-bookworm AS base

## Setup
ARG CONTEXT
WORKDIR /app
ENV APP_CONTEXT=${CONTEXT}

## Install
RUN apt-get -y update && apt-get -y upgrade && apt-get install --no-install-recommends -y \
    git \
    libpq-dev \
    postgresql-client \
 && docker-php-ext-install pdo_pgsql \
 && rm -rf /var/lib/apt/lists/*

## File copies
COPY scripts/entrypoint.sh .
COPY scripts/wait-for-it.sh scripts/
COPY scripts/service_env.sh scripts/
RUN chmod +x entrypoint.sh scripts/*.sh

## External Information
LABEL org.opencontainers.image.title="OpenSlides Media Service"
LABEL org.opencontainers.image.description="Service for OpenSlides which delivers media files."
LABEL org.opencontainers.image.licenses="MIT"
LABEL org.opencontainers.image.source="https://github.com/OpenSlides/openslides-media-service"

## Command
ENTRYPOINT ["./entrypoint.sh"]
CMD ["php", "-S", "0.0.0.0:9006", "public/index.php"]

# Development Image
FROM base AS dev

## File Copies
COPY public/ public/
COPY src/ src/

EXPOSE 9006

# Test Image
FROM base AS tests

## File Copies
COPY public/ public/
COPY src/ src/
COPY tests/ tests/
COPY dev/ dev/

## Command
STOPSIGNAL SIGKILL
CMD ["sleep", "inf"]

# Production Image
FROM base AS prod

## File Copies
COPY public/ public/
COPY src/ src/
EXPOSE 9006

## Run as unprivileged user with several worker processes
ENV PHP_CLI_SERVER_WORKERS=4
RUN adduser --system --no-create-home appuser && \
    chown -R appuser /app/

USER appuser