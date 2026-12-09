# openslides-media-service

Media service for OpenSlides 4

Delivers media files for OpenSlides. It stores the data in the database.

The service is written in Go and follows the conventions of the other
OpenSlides Go services (see [openslides-go](../lib/openslides-go)).

## Endpoints

- `GET /system/media/get/{file_id}`: Delivers a mediafile. The permission is
checked via the autoupdate service.
- `GET /system/media/get-meeting/{meeting_mediafile_id}`: Delivers a mediafile
of a meeting. The meeting mediafile id is resolved to the global mediafile id
via the autoupdate service.
- `POST /internal/media/upload_mediafile/`: Adds a new mediafile. Expects the
json body `{"file": "<base64>", "id": <int>, "mimetype": "<string>"}`.
- `POST /internal/media/duplicate_mediafile/`: Copies a mediafile. Expects the
json body `{"source_id": <int>, "target_id": <int>}`.
- `POST /internal/media/delete_mediafile/`: Removes a mediafile and its data.
Expects the json body `{"id": <int>}`. Deleting a mediafile that does not
exist is not an error.
- `GET /system/media/health`: Health check.

## Configuration

- `BIND`: Address the server listens on (default: `:9006`)
- `MEDIA_DATABASE_HOST`: Host of the database (default: `postgres`)
- `MEDIA_DATABASE_PORT`: Port of the database (default: `5432`)
- `MEDIA_DATABASE_NAME`: Name of the database (default: `openslides`)
- `MEDIA_DATABASE_USER`: Name of the database user (default: `openslides`)
- `MEDIA_DATABASE_PASSWORD_FILE`: Path to the (secret) file, which contains the
password (default: `/run/secrets/postgres_password`; in dev mode the password
is always assumed to be `openslides`)
- `MEDIA_CLIENT_CACHE_DURATION`: The duration in seconds a file should be
cached by a client (default: `86400`; disabled when: `0`; skipped in dev mode)
- `AUTOUPDATE_HOST`: Host of the autoupdate service (default: `autoupdate`)
- `AUTOUPDATE_PORT`: Port of the autoupdate service (default: `9012`)
- `AUTH_COOKIE_KEY_FILE`: Path to the file containing the key to validate the
auth cookies (default: `/run/secrets/auth_cookie_key`; in dev mode the default
key is `auth-dev-cookie-key`)
- `MESSAGE_BUS_HOST` / `MESSAGE_BUS_PORT`: Host and port of the redis server
for logout events (default: `localhost:6379`)

## Production setup

Use the provided Dockerfile. It creates the tables in Postgresql, if they
don't exist before startup.

## Development

The tests are written in Go and use a postgres database inside a docker
container (started via [dockertest](https://github.com/ory/dockertest)).

The command `make run-tests` builds the tests image and runs `go vet`,
`go test -race`, `gofmt` and `golangci-lint` inside the container.

The command `make run-dev` starts the service with a postgres database and
live code reload via CompileDaemon.
