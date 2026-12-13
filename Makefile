.PHONY: up down proto test lint run-embedder run-gateway

up:
	docker compose -f infra/docker-compose.yml up -d

down:
	docker compose -f infra/docker-compose.yml down

proto:
	cd proto && buf generate
	cd services/embedder && uv run python -m grpc_tools.protoc -I../../proto --python_out=../../proto/gen/python --pyi_out=../../proto/gen/python --grpc_python_out=../../proto/gen/python ../../proto/embed.proto

run-embedder:
	cd services/embedder && uv run python -m embedder.server

run-gateway:
	cd services/gateway && go run ./cmd/gateway

test:
	cd services/gateway && go test -v ./...
	cd services/embedder && uv run pytest

lint:
	cd services/gateway && go vet ./...
	cd services/embedder && uv run ruff check . && uv run mypy embedder
