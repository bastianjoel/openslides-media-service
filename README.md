# OpenSlides Media Service

The OpenSlides media service, written in Rust. It is the small service that
delivers media files stored in PostgreSQL to OpenSlides clients.

## Behavior

The service mirrors the former Python/Flask implementation 1:1:

| Route | Purpose |
| --- | --- |
| `GET /system/media/get/<file_id>` | Serve a media file (permission checked via autoupdate) |
| `GET /system/media/get-meeting/<meeting_mediafile_id>` | Serve a file referenced by a meeting mediafile |
| `POST /internal/media/upload_mediafile/` | Upload a base64-encoded file for a given id |
| `POST /internal/media/duplicate_mediafile/` | Duplicate the mediafile `source_id` as `target_id` |
| `GET /health` | Health check |

- Authentication: HS256-verified `refreshId` cookie (same secret handling as
  `osauthlib`, including `*_FILE` secret sources, the dev secret `openslides`
  and the dev cookie key `auth-dev-cookie-key`). Invalid logins redirect to `/`.
- Permissions are delegated to the autoupdate service
  (`http://<AUTOUPDATE_HOST>:<AUTOUPDATE_PORT>/internal/autoupdate?...`);
  request headers containing `content` are stripped and the `authentication`
  response header is forwarded to the client.
- Session tracking (logout blacklist) via the Redis message bus, equivalent to
  `osauthlib.session_handler`.
- Storage: PostgreSQL table `media.mediafile_data (id int primary key, data
  bytea, mimetype varchar(255))`. The schema and, with `MEDIA_ADD_TEST_FILES=1`,
  the test data are applied automatically at startup.
- An LRU cache (capacity 20) caches recently served media files in memory.
- Responses stream the file in `MEDIA_BLOCK_SIZE` chunks with
  `Content-Disposition: attachment` and (outside dev mode)
  `Cache-Control: private, max-age=<MEDIA_CLIENT_CACHE_DURATION>`.
- Errors are returned as `{"message": "Media-Server: ..."}` JSON with the
  matching status code (400/404/500).

## Configuration

All environment variables match the Python service:
`MEDIA_DATABASE_HOST`, `MEDIA_DATABASE_PORT`, `MEDIA_DATABASE_USER`,
`MEDIA_DATABASE_NAME`, `MEDIA_DATABASE_PASSWORD(_FILE)`, `MEDIA_BLOCK_SIZE`,
`MEDIA_CLIENT_CACHE_DURATION`, `MEDIA_ADD_TEST_FILES`, `AUTOUPDATE_HOST`,
`AUTOUPDATE_PORT`, `MESSAGE_BUS_HOST`, `MESSAGE_BUS_PORT`,
`MESSAGE_BUS_PASSWORD(_FILE)`, `OPENSLIDES_DEVELOPMENT`, plus `HOST`/`PORT`
(default `0.0.0.0:9006`).

## Build & run

```sh
cargo build --release          # binary: target/release/openslides-media-service
cargo test                     # unit tests
docker compose up -d           # run with Postgres + Redis (dev mode, port 9006)
```

The Docker image packages the binary built on the host (see `Dockerfile`), so
always run `make release` before a `docker build`. The OpenSlides monorepo dev
setup (`make dev media`) builds the `dev` stage of the same Dockerfile; it
works the same way, so run `make release` there too when code changed (the
service is a compiled binary, source hot-reload does not apply).

## Source layout

| File | Former Python counterpart |
| --- | --- |
| `src/main.rs` | `mediaserver.py` (app setup, routes, shutdown) |
| `src/config.rs` | `config_handling.py` |
| `src/handlers.rs` | route handlers in `mediaserver.py` |
| `src/database.rs` | `database.py` |
| `src/cache.rs` | `cache.py` |
| `src/auth.rs` | `auth.py` + `osauthlib` JWT/cookie verification |
| `src/autoupdate.rs` | `check_file_id`/`check_meeting_mediafile_id` from `auth.py` |
| `src/sessions.rs` | `osauthlib.session_handler` + `message_bus` |
| `src/error.rs` | `exceptions.py` |