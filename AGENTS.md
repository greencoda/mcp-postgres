# AGENTS.md

Guidance for AI coding agents working in **mcp-postgres**. `CLAUDE.md` is a symlink to this
file; keep everything here.

## How to operate

Work as a **staff software engineer with deep expertise in Go** who ships high-quality software:
someone whose instinct is to make the system *simpler*, not to show off. Concretely:

- **Understand before you change.** Read the surrounding code and follow existing patterns before
  introducing new ones. Match the style, naming, and structure already in the package.
- **Prefer small, reversible, correct changes** over large speculative ones. Solve the problem in
  front of you; don't add abstractions, config, or flexibility that isn't earned by a real need.
- **Leave the code clearer than you found it**, but don't reformat or refactor unrelated code in the
  same change; it hides the real diff.
- **Be honest about state.** If tests fail, say so and show the output. If something is unverified,
  say that. Don't claim done until `just test` and `just lint` pass.

## Project overview

**mcp-postgres** is a **generic, reusable MCP (Model Context Protocol) server** for PostgreSQL.
It exposes four read-only tools to AI agents
over stateless Streamable HTTP at `/mcp` (plain JSON responses, no sessions). It has **zero
knowledge of any specific schema**: the connected DB user's grants are the security boundary.

HTTP paths (`/actuator/health/*`, `/actuator/prometheus`, OAuth endpoints) and metric names are
part of the public interface. Don't rename them without flagging it as a breaking change. The
image is configured through a mounted `/mcp-config.yaml`, not environment variables.

Authentication on `/mcp` accepts, in order: a configured client's `clientSecret` (API key), an OAuth access
token issued by the built-in authorization server, or an MCP gateway JWT verified via
JWKS.

## Tech stack

| Concern           | Choice                                                                 |
|-------------------|------------------------------------------------------------------------|
| Language          | **Go 1.27.4**                                                          |
| HTTP framework    | **Gin** (`github.com/gin-gonic/gin`), CORS via `gin-contrib/cors`      |
| DI                | **Uber fx** (`go.uber.org/fx`)                                         |
| Database          | **pgx/v5** pool (`github.com/jackc/pgx/v5/pgxpool`)                    |
| Logging           | **zerolog** (`github.com/rs/zerolog`)                                  |
| Config            | **confiq** YAML (`github.com/greencoda/confiq`) + `${VAR:default}` expansion |
| MCP               | **go-sdk** (`github.com/modelcontextprotocol/go-sdk`)                  |
| JWT / JWKS        | **golang-jwt/v5** + **MicahParks/keyfunc/v3**                          |
| Metrics           | **Prometheus** (`client_golang`) + `zsais/go-gin-prometheus`           |
| Shared libs       | `github.com/greencoda/pkg`                                             |
| Linting           | **golangci-lint** (`.golangci.yaml`, gci import ordering)              |
| Testing           | `go test`, **goconvey**                                                |
| Task runner       | **just** (`justfile`), tool versions pinned in `mise.toml`             |

## Build, run & test

Use the `just` targets:

```shell
just init-configs      # copy configs/mcp-config.tpl.yaml → configs/mcp-config.yaml
just up                # docker compose: local PostgreSQL primary/replica + Prometheus
just run               # go run cmd/main.go -c configs/mcp-config.yaml
just down              # stop local infra
just deps              # go mod tidy + go mod vendor
just test              # unit tests with coverage                <-- the gate for "done"
just test-cover        # unit tests and open coverage HTML
just test-integration  # throwaway postgres:16-alpine on 127.0.0.1:55432 + DB integration tests
just lint              # golangci-lint run                       <-- also a gate
just docker-build      # build mcp-postgres:local (needs GITHUB_TOKEN)
just mcp-test          # run the MCP Inspector in Docker
```

Local services: MCP endpoint http://localhost:8080/mcp, health http://localhost:8080/actuator/health.

Dependencies are vendored (`just deps`; `vendor/` is git-ignored,
golangci-lint runs with `modules-download-mode: vendor`, and the Docker build re-vendors).

### Versioning

Versions are managed by the release process: **never change the version in `go.mod` by hand**.

### Config files

`configs/mcp-config.yaml` is local, git-ignored, and may hold real credentials (database password, client secrets).
**Do not stage or commit them**; leave that to the developer. Only the template
(`configs/mcp-config.tpl.yaml`) is committed. The Docker image bakes in
no config: it expects `mcp-config.yaml` mounted at `/mcp-config.yaml`.

## Project layout

Package-by-layer under `internal/`:

- `app/mcp/` — fx app wiring; `submodule/` holds one `fx.Module` per layer
- `config/` — config structs, one sub-package per YAML section (`app`, `auth`, `database`, `mcp`,
  `oauth`, `query`, `server`); `loader/` reads the YAML and expands `${VAR:default}`
- `controller/` — HTTP handlers: `health`, `oauth` (authorization server), `smokeTests`
- `middleware/` — `auth` (Bearer auth on `/mcp`), `securityHeaders`
- `service/` — `database` (tools' SQL), `apiKey` (`auth.clients` registry), `oauth` (sealed codes/tokens),
  `jwt` (JWKS validation)
- `client/postgres/` — pgx pool creation and JDBC URL translation
- `mcp/` — MCP server and transport; `mcp/tool/` holds the tool definitions
- `server/mcp/` — Gin router and HTTP server lifecycle
- `instrumentation/` — zerolog/fx logging and Prometheus metrics
- `clientContext/` — authenticated client identity carried in the request context
- `testutil/` — real collaborators (registry, OAuth service, metrics) for HTTP-level tests
- `util/web/` — base URL (forwarded headers) and log sanitising helpers

Controllers are thin: bind the request, call a service, write the response. Business logic lives
in services. Clients are pure I/O wrappers with no business logic.

### Key files

| File | Purpose |
|------|---------|
| `internal/service/database/databaseService.go` | Table discovery, `describe_table`, SQL validation and read-only query execution: the core of the server |
| `internal/service/database/row.go` | Converts pgx values to JSON (column order kept, timestamps as RFC 3339, unknown types as text) |
| `internal/service/database/guidelines.go` | `query_guidelines` text |
| `internal/mcp/tool/*.go` | The four tool definitions, schemas and annotations; `repository.go` has the error envelope and timing metric |
| `internal/middleware/auth/authMiddleware.go` | Bearer auth: API key → OAuth token → JWT |
| `internal/controller/oauth/oauthController.go` | RFC 8414/9728 metadata, `/register`, `/authorize`, `/token` |
| `internal/service/oauth/oauthService.go` | AES-256-GCM sealed codes (`mcpc_`), tokens (`mcpt_`) and dynamic client IDs (`mcpd_`) |
| `internal/service/apiKey/apiKeyRegistry.go` | `auth.clients` registry, constant-time checks |
| `internal/client/postgres/postgresClient.go` | Pool config, `default_transaction_read_only=on`, JDBC → libpq URL |
| `internal/server/mcp/router.go` | All routes, CORS, metrics middleware |
| `internal/instrumentation/metrics/metrics.go` | Custom metrics (names are part of the public interface) |

## MCP tools

Each tool lives in its own file in `internal/mcp/tool/` and registers itself from an `init()`
function via `addToolRegistrar`; `Repository.RegisterTools` adds them to the server.

| Tool | File | Idempotent | Description |
|------|------|------------|-------------|
| `query_guidelines` | `toolQueryGuidelines.go` | yes | Row limit, response format, allowed SQL, timeout, workflow, plus custom instructions |
| `list_tables` | `toolListTables.go` | no | Tables/views in the schema the role can `SELECT`, filtered by `query.allowedTables` |
| `describe_table` | `toolDescribeTable.go` | yes | Table comment and column metadata from `information_schema` / `pg_catalog` |
| `query_database` | `toolQueryDatabase.go` | no | Runs a SELECT in a read-only transaction that is always rolled back |

All tools have `readOnlyHint=true`, `destructiveHint=false`, `openWorldHint=false`. Every tool
returns a JSON **object** matching its `OutputSchema` (never a bare array; `structuredContent`
must be an object). Failures return `errorResult(err)`: `{"error": {"code": "VALIDATION_ERROR"
| "INTERNAL_ERROR", "message": "..."}}`, where `database.ValidationError` maps to
`VALIDATION_ERROR`.

### Adding a new MCP tool

1. Add `internal/mcp/tool/tool<Name>.go` with an `init()` that calls `addToolRegistrar`, using
   `mcp_sdk.AddTool` with a `Name`, `Title`, `Description` that points to the next step in the
   workflow, `readOnlyAnnotations(idempotent)` and an `OutputSchema` (`mustSchema`).
2. Put the logic in `service/database` behind `IService`; the handler only calls the service
   inside `r.timed(ctx, <tool>, ...)` and wraps errors with `errorResult`.
3. If it queries the DB, reuse `executeReadOnly` (or the same pattern: READ ONLY transaction,
   `statement_timeout`, unconditional rollback).
4. Update the fake in `internal/mcp/mcpTransport_test.go`, add unit tests, and extend the
   integration test if it touches SQL. Consider adding a smoke test in
   `controller/smokeTests`.

## Configuration

The binary takes `-c <config.yaml>`. Config structs use `cfg:"name,default=..."` tags and are
loaded per section with `config.LoadConfigFromSetWithPrefix`; validation lives in each
`NewConfig`. See `docs/configuration.md` for the full YAML reference.

There are no per-setting environment variables. Any string value in the YAML may use
`${VAR}` / `${VAR:default}` so secrets can come from the environment (e.g.
`password: "${DB_PASSWORD}"`). The Docker image takes the file mounted at `/mcp-config.yaml`.

`query.allowedTables` restricts `list_tables` and `describe_table` only; `query_database` can read
anything the DB role can. This is a known gap; don't
document it as an access control.

## Critical constraints

### Never break read-only enforcement

`query_database` enforces write prevention at independent layers. All must remain intact:

1. **Application** (`validateSQL`): normalised SQL must start with `SELECT` or `WITH`.
2. **Session** (`postgresClient.go`): every connection sets `default_transaction_read_only=on`.
3. **Transaction** (`executeReadOnly`): each query runs in `BeginTx(AccessMode: pgx.ReadOnly)`
   and is **always** rolled back, with `statement_timeout` set via `set_config(..., true)`.
4. **Cursor**: the SQL is run as `DECLARE ... CURSOR FOR <sql>` over the extended protocol, so
   PostgreSQL rejects multiple statements and data-modifying CTEs; rows are fetched with
   `FETCH FORWARD maxRows+1` to detect truncation.

Do not remove, weaken, or reorder any of these controls.

### Never hardcode schema knowledge

The database service must remain schema-agnostic. All discovery goes through
`information_schema` / `pg_catalog`. Never add hardcoded table names, column names, or
schema-specific logic.

### Never weaken authentication

- Secrets and PKCE challenges are compared with `crypto/subtle.ConstantTimeCompare`; keep it so.
- Configured (`auth.clients`) clients **must** authenticate with their client secret at `/token`. Don't reintroduce a
  PKCE-only path for them: `/authorize` auto-approves configured clients, so that would let anyone
  who knows a `client_id` obtain a token.
- OAuth values are sealed with AES-256-GCM using the type prefix as additional data; don't change
  the format without considering that every outstanding token becomes invalid (and bump the HKDF
  info string if you do).
- JWTs: only asymmetric algorithms (`validMethods`) are accepted.
- Never log secrets, tokens, codes, API keys, passwords or full SQL literals. Use
  `web.SanitizeForLog` for user-controlled values and `summarizeSQLForLog` for SQL.

### Keep metric label sets bounded

Client labels use the `auth.clients` name, `jwt` or `dynamic`; `describe_table` counts only existing
tables; HTTP metrics use the route template. Don't add labels from raw user input.

## Coding conventions

- **Idiomatic Go.** Keep functions small and single-purpose; name things for intent; avoid
  unnecessary indirection.
- **Constructor injection everywhere.** Every type wired by Uber fx takes its dependencies through
  a `*Params` struct (embedding `fx.In`) and is constructed by a `New*` function registered in the
  relevant `internal/app/mcp/submodule` module. Never instantiate injected types outside the DI
  graph (tests may call `New*` directly).
- **Interfaces for collaborators.** Services expose an `IService`/`IRegistry`/`IValidator`
  interface defined in the same file as the implementation, so tests can substitute fakes.
- **Zerolog for all logging.** Use structured fields (`log.Info().Str("key", val).Msg("...")`),
  never `fmt.Sprintf` in log calls, and never log secrets, tokens, or API keys.
- **Import grouping.** `golangci-lint` enforces gci import ordering as configured in
  `.golangci.yaml` (standard → third-party → aliased → `github.com/greencoda/pkg` → dot imports →
  `github.com/greencoda/mcp-postgres`). Package aliases follow `<name>_<layer>`
  (e.g. `database_service`, `oauth_config`). Run `just lint` to verify.
- **Comments explain *why*, not *what*.** Skip comments that restate the code. Add one when there
  is a non-obvious constraint, workaround, or invariant.
- **No schema ownership.** The server runs no migrations.

## Testing

- Tests use **goconvey** (`Convey` / `So`) with the standard `go test` runner. Unit tests use
  hand-written fakes and `internal/testutil`; there is no mock generator.
- `just test` runs every package. The database integration test
  (`internal/service/database/databaseService_integration_test.go`) is skipped unless
  `MCP_TEST_DATABASE_URL` is set; `just test-integration` starts a throwaway
  `postgres:16-alpine` on `127.0.0.1:55432` and runs it. Run it when changing SQL, row
  conversion or read-only enforcement.
- Test write rejection whenever you touch `validateSQL` or `executeReadOnly`.

## Deployment & release

- Image: `docker/Dockerfile` (multi-stage `golang:1.27.4-alpine` → `alpine:3.24.3`, non-root
  UID 10100, RDS `eu-west-1` CA bundle in the trust store, healthcheck on
  `/actuator/health/liveness`). It runs `/usr/local/bin/app -c /mcp-config.yaml`; the config is mounted, not baked in.
- Kubernetes deployment guide: `docs/deploying.md`. Multiple replicas must share
  `oauth.secret`.

## Definition of done

A change is done when:

1. `just test` passes cleanly (and `just test-integration` when SQL/DB behaviour changed).
2. `just lint` passes with no new warnings.
3. New or changed behavior is covered by tests.
4. Docs (`README.md`, `docs/`) are updated if env vars, endpoints, metrics or
   behaviour changed.
5. No config files with real credentials are staged.
6. No unrelated churn in the diff.

## Commit & PR conventions

- **Commits** are small and focused, present-tense imperative subject (`Add statement timeout to
  describe_table`), ~72-char subject, with a body explaining *why* when it isn't obvious. Don't mix
  refactors with behavioral changes in one commit.
- **Branch off `main`**; don't commit directly to `main`.
- **PRs** should have a clear title with a Conventional-Commits type prefix (`feat:`, `fix:`,
  `docs:`, `chore:`, `refactor:`, `test:`) and a description covering what changed, why, and how
  it was verified.
- Only commit or push when the user asks.

## When to ask vs. act

- **Act** on well-specified tasks and obvious, low-risk decisions: pick the option consistent with
  existing code and proceed, noting the choice.
- **Ask first** when a decision is genuinely the user's: ambiguous requirements, a breaking change
  to env vars/paths/metrics/tool output, adding or upgrading a dependency, changing security or
  authentication behavior, or anything hard to reverse or outward-facing.
- When you assume something to keep moving, state the assumption so it can be corrected.
