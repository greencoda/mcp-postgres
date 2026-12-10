TEST_PACKAGES := `go list ./... | grep -v /mocks/ | tr '\n' ' '`
TEST_DATABASE_URL := "postgres://admin:admin@127.0.0.1:55432/mcp_test?sslmode=disable"

_default:
  @just --choose

[group('run')]
run:
  go run cmd/main.go -c configs/mcp-config.yaml

[group('run')]
up:
  docker compose up -d

[group('run')]
down:
  docker compose down

[group('setup')]
deps:
  go mod tidy
  go mod vendor

[group('setup')]
init-configs:
  @if [ -f configs/mcp-config.yaml ]; then \
    echo "configs/mcp-config.yaml already initialized"; \
  else \
    cp configs/mcp-config.tpl.yaml configs/mcp-config.yaml; \
  fi

[group('build')]
docker-build:
  docker build -f docker/Dockerfile -t mcp-postgres:local .

[group('test')]
test:
  @echo "Running tests..."
  @go test {{TEST_PACKAGES}} -cover

[group('test')]
test-cover:
  go test {{TEST_PACKAGES}} -cover -coverprofile=coverage.out && go tool cover -html=coverage.out

# Runs the database integration tests against a throwaway PostgreSQL container.
[group('test')]
test-integration:
  #!/usr/bin/env sh
  set -e
  docker run -d --rm --name mcp-postgres-it -e POSTGRES_USER=admin -e POSTGRES_PASSWORD=admin \
    -e POSTGRES_DB=mcp_test -p 127.0.0.1:55432:5432 postgres:16-alpine >/dev/null
  trap 'docker stop mcp-postgres-it >/dev/null' EXIT
  until docker exec mcp-postgres-it pg_isready -U admin -d mcp_test >/dev/null 2>&1; do sleep 1; done
  MCP_TEST_DATABASE_URL="{{TEST_DATABASE_URL}}" go test ./internal/service/database/ -run Integration -count=1 -v

[group('test')]
lint:
  golangci-lint run

[group('test')]
mcp-test:
	docker run --rm \
	  -p 127.0.0.1:6274:6274 \
	  -p 127.0.0.1:6277:6277 \
	  -e HOST=0.0.0.0 \
	  -e MCP_AUTO_OPEN_ENABLED=false \
	  ghcr.io/modelcontextprotocol/inspector:latest
