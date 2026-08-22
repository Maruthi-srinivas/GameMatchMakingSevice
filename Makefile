.PHONY: up up-d up-workers down down-v ps logs-api logs-worker migrate test

up:
	docker compose up --build

up-workers:
	docker compose up --build --scale worker=2

up-d:
	docker compose up --build -d

down:
	docker compose down

down-v:
	docker compose down -v

ps:
	docker compose ps

logs-api:
	docker compose logs -f api

logs-worker:
	docker compose logs -f worker

migrate:
	docker compose run --rm migrations

test:
	docker compose --profile test run --rm test
