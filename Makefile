SERVICE := media

.PHONY: build release test lint check-fmt check-clippy up down logs

## Build

build:
	cargo build

release:
	cargo build --release

## Tests

test:
	cargo test

## Development

up:
	docker compose up -d --build

down:
	docker compose down -v

logs:
	docker compose logs -f media

## Quality

lint: check-fmt check-clippy

check-fmt:
	cargo fmt --check

check-clippy:
	cargo clippy --all-targets -- -D warnings