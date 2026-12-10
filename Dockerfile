# The Rust binary is built on the host (`make release`), the Dockerfile only
# packages it into a slim runtime image. This keeps image builds fast and works
# in environments without access to a Rust builder image.
#
# Run `make release` before `docker build` / `docker compose build`.

########## Runtime ##########
FROM debian:bookworm-slim AS runtime

LABEL org.opencontainers.image.title="OpenSlides Media Service"
LABEL org.opencontainers.image.description="Service for OpenSlides which delivers media files."
LABEL org.opencontainers.image.licenses="MIT"
LABEL org.opencontainers.image.source="https://github.com/OpenSlides/openslides-media-service"

# Ignored; the OpenSlides monorepo dev setup passes CONTEXT=dev.
ARG CONTEXT

RUN useradd --system --no-create-home appuser

COPY target/release/openslides-media-service /usr/local/bin/openslides-media-service

USER appuser
EXPOSE 9006

ENTRYPOINT ["openslides-media-service"]

########## Development ##########
# Stage used by the OpenSlides monorepo dev setup
# (dev/docker/docker-compose.dev.yml builds with `--target dev`). The service
# is a compiled binary, so source hot-reload via mounted files does not apply;
# run `make release` and rebuild the image to pick up code changes.
FROM runtime AS dev