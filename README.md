# mcp-postgres

A generic, reusable [Model Context Protocol](https://modelcontextprotocol.io) (MCP) server
for PostgreSQL databases, written in Go. Deploy it against any PostgreSQL database; the
connected DB user's grants determine what the AI agent can access.

Works with **any MCP-compatible AI tool**: Claude Code, Claude Desktop, GitHub Copilot,
ChatGPT Desktop, Cursor, Windsurf, and more.

---

## Goal

Give AI agents safe, read-only SQL access to any PostgreSQL database, with no integration
code required. Point the server at a database, hand out credentials, and your Support,
Product Managers, and Team can query data in plain English through their AI tool of choice.

---

## Imagine querying your database in plain English

Ask your AI assistant directly, no SQL required:

```
> What tables are available in the social-subscriptions-db MCP?

> Describe the mcp_accounts table.

> How many subscriptions are there right now?

> Show me the top 10 accounts by number of subscriptions.

> Which providers have more than 1000 accounts?

> Are there any accounts with subscriptions but no linked workspace?
```

The AI calls `list_tables`, `describe_table`, and `query_database` behind the scenes, translates
your question into a safe read-only SQL statement, and returns results in a readable
format.

---

## Compatible AI tools

| Tool | Auth method | Notes |
|---|---|---|
| [Claude Code](https://claude.ai/code) (CLI) | Bearer API key | `--header` flag |
| [Claude Desktop](https://claude.ai/download) | OAuth 2.0 (authorization code + PKCE) | Settings → Connectors |
| [GitHub Copilot](https://github.com/features/copilot) | OAuth 2.0 (authorization code + PKCE) | MCP server settings |
| [ChatGPT Desktop](https://openai.com/chatgpt/desktop/) | OAuth 2.0 (authorization code + PKCE) | Settings → Connected Apps |
| [Cursor](https://www.cursor.com/) | Bearer API key | `.cursor/mcp.json` |
| [Windsurf](https://windsurf.com/) | Bearer API key | `mcp_config.json` |

Any tool that supports [remote MCP](https://modelcontextprotocol.io/specification/2025-03-26/basic/transports)
with a Bearer token or OAuth 2.0 will work. The server uses stateless Streamable HTTP with
plain JSON responses: each `POST /mcp` is fully self-contained, so no sticky routing or
session management is needed.

→ [Detailed setup guide for each tool](docs/connecting-ai-tools.md)

---

## Expose your Postgres DB through MCP

### 1. Start the server (Docker)

The image has no config of its own. Create a `mcp-config.yaml` (start from
[`configs/mcp-config.tpl.yaml`](configs/mcp-config.tpl.yaml)) and mount it at `/mcp-config.yaml`.
`auth.clients` holds one entry per user or tool:

```yaml
app:
  releaseStage: "production"

database:
  url: "postgres://host:5432/mydb?sslmode=require"
  user: "myuser"
  password: "mypassword"

auth:
  clients:
    alice:
      clientID: "alice@example.com"
      clientSecret: "paste-output-of-openssl-rand-hex-32"
    bob:
      clientID: "bob@example.com"
      clientSecret: "paste-output-of-openssl-rand-hex-32"

oauth:
  # openssl rand -base64 48
  secret: "paste-output-of-openssl-rand-base64-48"
```

Run the container:

```bash
docker run -p 8080:8080 \
    -v $(pwd)/mcp-config.yaml:/mcp-config.yaml:ro \
    greencoda/mcp-postgres:latest
```

`database.url` accepts a libpq URL (`postgres://...`), a libpq key/value string, or a
`jdbc:postgresql://...` URL. `oauth.secret` signs and encrypts OAuth tokens; it is
optional for a single container, but must be set (and identical on every replica) in
production. The file holds credentials, so keep it out of git. To keep them out of the file,
reference environment variables as `${DB_PASSWORD}` and pass them with `-e`. See [configuration.md](docs/configuration.md) for
every key.

**Optional:** override the per-query timeout (default 50 seconds) with `query.timeoutSeconds`:

```yaml
query:
  timeoutSeconds: 120
```

To add schema-specific notes that the AI will read at the start of every session,
mount a plain-text or markdown file and set `query.customInstructionsFile`:

```yaml
query:
  customInstructionsFile: "/run/config/instructions.md"
```

```bash
docker run -p 8080:8080 \
    -v $(pwd)/mcp-config.yaml:/mcp-config.yaml:ro \
    -v $(pwd)/instructions.md:/run/config/instructions.md:ro \
    greencoda/mcp-postgres:latest
```

The server supports three auth methods simultaneously:

| Method | How it works | Used by |
|---|---|---|
| **Bearer API key** | `Authorization: Bearer <clientSecret>` on every request | Claude Code, Cursor, Windsurf |
| **OAuth 2.0 (authorization code + PKCE)** | Browser-based flow; server issues a short-lived Bearer token | Claude Desktop, GitHub Copilot, ChatGPT |
| **MCP gateway JWT** | JWT forwarded by the MCP gateway; verified via JWKS | MCP gateway (`auth.jwksURI`) |

### 2. Connect your AI tool

---

#### Claude Code (CLI): Bearer API key

```bash
claude mcp add my-db \
  --transport http http://localhost:8080/mcp \
  --header "Authorization: Bearer <clientSecret>"
```

Then ask in plain English:

```bash
claude
> How many accounts were created this month?
```

Or one-liner mode:

```bash
claude -p "Using the my-db MCP, show me the top 10 accounts by subscriptions."
```

→ [Full Claude Code guide](docs/connecting-ai-tools.md#claude-code)

---

#### Claude Desktop: OAuth 2.0

Claude Desktop only supports OAuth for remote MCP servers. The built-in authorization server
handles this; no extra infrastructure is needed.

In Claude Desktop → **Settings → Connectors → Add custom connector**:

![Claude Desktop connector settings](docs/images/claude-desktop.png)

- **Remote MCP server URL**: `https://your-server/mcp`
- **Advanced settings → OAuth Client ID**: the `clientID` value from `auth.clients`
- **Advanced settings → OAuth Client Secret**: the `clientSecret` value from `auth.clients`
  (required: configured clients must authenticate with their secret)

Or leave both advanced fields empty: Claude Desktop then registers itself dynamically and
the server shows a login form where you enter your configured `clientID` and
`clientSecret`.

→ [Full Claude Desktop guide](docs/connecting-ai-tools.md#claude-desktop)

---

#### GitHub Copilot: OAuth 2.0

GitHub Copilot (CLI and VS Code extension) supports remote MCP via OAuth.

- **MCP server URL**: `https://your-server/mcp`
- **OAuth Client ID**: the `clientID` value from `auth.clients`
- **OAuth Client Secret**: the `clientSecret` value from `auth.clients`

→ [Full GitHub Copilot guide](docs/connecting-ai-tools.md#github-copilot)

---

#### ChatGPT Desktop: OAuth 2.0

In ChatGPT Desktop → **Settings → Connected Apps → Add MCP server**:

- **Server URL**: `https://your-server/mcp`
- **OAuth Client ID**: the `clientID` value from `auth.clients`
- **OAuth Client Secret**: the `clientSecret` value from `auth.clients`

→ [Full ChatGPT Desktop guide](docs/connecting-ai-tools.md#chatgpt-desktop)

---

#### Cursor: Bearer API key

Add to `.cursor/mcp.json` in your project (or `~/.cursor/mcp.json` globally):

```json
{
  "mcpServers": {
    "my-db": {
      "url": "https://your-server/mcp",
      "headers": {
        "Authorization": "Bearer <clientSecret>"
      }
    }
  }
}
```

→ [Full Cursor guide](docs/connecting-ai-tools.md#cursor)

---

#### Windsurf: Bearer API key

Add to `~/.codeium/windsurf/mcp_config.json`:

```json
{
  "mcpServers": {
    "my-db": {
      "serverUrl": "https://your-server/mcp",
      "headers": {
        "Authorization": "Bearer <clientSecret>"
      }
    }
  }
}
```

→ [Full Windsurf guide](docs/connecting-ai-tools.md#windsurf)

---

### Kubernetes

→ [Step-by-step K8s deployment guide](docs/deploying.md)

→ [Full configuration reference](docs/configuration.md)

→ [Database security hardening (replica, read-only user, sanitised views)](docs/database-security.md)

---

## MCP Tools

| Tool | Description |
|---|---|
| **`query_guidelines`** | Read-first onboarding guide: row limits, response format, allowed SQL, timeout, and recommended workflow. Returns `{"guidelines": "..."}` |
| `list_tables` | Lists accessible tables and views with column counts and sample columns. Returns `{"tables": [{table_name, table_type, column_count, sample_columns}]}` |
| `describe_table` | Takes `tableName`. Returns `{ "table_comment"?: "...", "columns": [{ column_name, data_type, is_nullable, character_maximum_length, numeric_precision, column_default, column_comment? }] }` |
| `query_database` | Takes `sql`. Executes a SELECT inside a `READ ONLY` transaction that is always rolled back; returns `{"rows": [...], "row_count": N, "query_time_ms": N, "query_metadata": {"sql_hash": "...", "timeout_seconds": N, "max_rows": N}}` |

All four tools are annotated `readOnlyHint=true`, `destructiveHint=false`,
`openWorldHint=false`. Tool failures return an error result whose text is
`{"error": {"code": "VALIDATION_ERROR" | "INTERNAL_ERROR", "message": "..."}}`.

---

## AUX: AI User Experience

Features designed to reduce agent round trips and surface actionable context at every step,
adapted from production MCP server patterns.

| Feature | How it helps |
|---|---|
| **Guided discovery chain** | Every tool description cross-references the next step: `query_guidelines → list_tables → describe_table → query_database`. Agents always know what to call next. |
| **`query_guidelines` tool** | First-class onboarding tool. Returns row limits, response format, allowed SQL, timeout, time-based query patterns, and best practices; call it before the first query. Append your own schema notes via `query.customInstructionsFile`. |
| **Structured response envelope** | `query_database` returns `{"rows": [...], "row_count": N, "query_time_ms": N, "query_metadata": {"sql_hash": "...", "timeout_seconds": N, "max_rows": N}}`, so agents get count, timing, and execution metadata without extra calls. Row keys keep the column order of the `SELECT`. |
| **Truncation detection** | When the row limit (1000) is reached, `"truncated": true` and a `"truncation_message"` tell the agent exactly how to recover (add `WHERE`, `LIMIT`, or aggregates). |
| **Sample columns in `list_tables`** | Returns the first 5 column names per table so agents can assess relevance without a separate `describe_table` call. |
| **Table and column comments in `describe_table`** | Surfaces PostgreSQL `COMMENT ON TABLE` as `table_comment` and `COMMENT ON COLUMN` as `column_comment` per column. Both omitted when `null`, which keeps output clean for undocumented tables. |
| **Error recovery hints** | Query failures include a hint pointing back to `describe_table` / `list_tables`, so agents can self-correct without user intervention. |

---

## Operational endpoints

| Path | Auth | Purpose |
|---|---|---|
| `/mcp` | Bearer | MCP Streamable HTTP endpoint |
| `/health` | none | `{"status": "ok", "version": "...", "service": "..."}` for the MCP gateway |
| `/actuator/health` | none | Overall status including a database ping; `503 {"status": "DOWN"}` when the DB is unreachable |
| `/actuator/health/liveness`, `/actuator/health/readiness` | none | Kubernetes probes; do not check the database, so a DB outage does not restart or unroute pods |
| `/actuator/prometheus` | none | Prometheus metrics |
| `/smoke-tests` | none | Smoke-test definitions for the MCP server |
| `/.well-known/oauth-protected-resource`, `/.well-known/oauth-authorization-server` | none | OAuth discovery metadata (RFC 9728 / RFC 8414) |
| `/register`, `/authorize`, `/token` | none | OAuth dynamic registration, authorization and token endpoints |

### Metrics

Custom metrics are exported with a constant
`application="<app name>"` label:

| Metric | Labels |
|---|---|
| `mcp_auth_requests_total` | `result`, `client` |
| `mcp_tool_duration_seconds` (histogram) | `tool` (`query_database` is labelled `query`), `status`, `client` |
| `mcp_query_rows` (histogram) | `client` |
| `mcp_describe_table_calls_total` | `client`, `table` (only counted for tables that exist) |
| `mcp_tool_rejected_total` | `client`, `tool`, `reason` |

HTTP request metrics are exported with the `http` subsystem prefix and labelled by route
template. Go runtime and process metrics are included.

---

## Troubleshooting

Problem                              | Fix
------------------------------------ | -----------------------------------------------------------------------
`401 Unauthorized`                   | Verify the client secret matches an entry in `auth.clients`
OAuth flow fails with `invalid_client` at `/token` | configured clients must send their client secret; enter it in the AI tool, or leave Client ID/Secret empty to use the login form
OAuth tokens stop working after a restart or on another pod | Set `oauth.secret` to the same value (at least 32 bytes) on every replica
MCP gateway JWT rejected   | Check `auth.jwksURI` is set correctly; if `auth.jwksVerifyClaims` is `true`, ensure `user.email` matches a `clientID` in `auth.clients`
No tools available after connecting  | Restart the AI tool; MCP servers are discovered at session start
Server not reachable                 | Confirm the container is running (`docker ps`) and the URL/port are correct
Startup warning "ignoring JDBC-only parameters in database URL" | Those parameters have no effect; translate them to libpq equivalents if they matter (see [configuration.md](docs/configuration.md#database-url))

---

## Removing the Server

```bash
# Claude Code
claude mcp remove my-db

# Cursor / Windsurf: delete the entry from mcp.json / mcp_config.json

# Claude Desktop / GitHub Copilot / ChatGPT: remove via the tool's Connectors/Settings UI
```

---

## Contributing

### Requirements

- [Go](https://go.dev/dl/) 1.27.4+
- [just](https://github.com/casey/just)
- [mise](https://mise.jdx.dev/) for pinned tool versions (`golangci-lint`, `fzf`; see `mise.toml`)
- [Docker](https://www.docker.com/) for local PostgreSQL, integration tests and image builds

### Run locally

```bash
just init-configs   # configs/mcp-config.tpl.yaml → configs/mcp-config.yaml
just up             # docker compose: PostgreSQL primary (5432) + replica (5433) + Prometheus (9090)
just run            # go run cmd/main.go -c configs/mcp-config.yaml
just down           # stop local infra
```

The server listens on http://localhost:8080 (`/mcp`, `/actuator/health`). Edit
`configs/mcp-config.yaml` for your local setup; it is git-ignored.

### Build & test

```bash
just deps              # go mod tidy + go mod vendor
just test              # unit tests with coverage
just test-cover        # unit tests + open the coverage HTML report
just test-integration  # throwaway postgres:16-alpine on 127.0.0.1:55432 + database integration tests
just lint              # golangci-lint (includes gci import ordering)
just docker-build      # build mcp-postgres:local (needs GITHUB_TOKEN)
just mcp-test          # MCP Inspector on http://localhost:6274
```

---

## Release

- Tagged commits (`v*`) push `greencoda/mcp-postgres:{tag}` to Docker Hub

---

## Security

- API keys validated on every request using constant-time comparison (`crypto/subtle`)
- OAuth 2.0 authorization code flow with PKCE (S256 only) for tools that require it (Claude
  Desktop, GitHub Copilot, ChatGPT Desktop). Authorization codes, access tokens and dynamic
  client IDs are self-contained AES-256-GCM sealed values keyed from `oauth.secret`, so any
  replica can verify them without shared storage. Codes live 5 minutes, tokens 1 hour,
  dynamic registrations 24 hours
- Configured OAuth clients must authenticate at `/token` with their client secret; clients
  that cannot hold a secret register dynamically and the user logs in with a configured
  client's credentials on the `/authorize` form
- **Three auth methods active simultaneously**: `Authorization: Bearer <clientSecret>` for
  API key clients; `Authorization: Bearer <mcpt_...>` for OAuth clients;
  `Authorization: Bearer <jwt>` for MCP gateway clients (when `auth.jwksURI` is set)
- Optional claim verification (`auth.jwksVerifyClaims: true`) restricts MCP gateway JWT
  access to users whose email/id matches a `clientID` in `auth.clients`. Only asymmetric
  JWT algorithms (RS*, ES*, PS*) are accepted
- Client credentials are read at startup; rotate them by updating the config and restarting (a rolling restart on Kubernetes)
- DB user grants are the authoritative schema-level security boundary
- `query.allowedTables` filters `list_tables` and `describe_table` only; `query_database` can
  still read any table the DB role can. Use DB grants to restrict data access
- `query.logQueries: true` logs a hash and a literal-masked summary of every query at INFO level
  with the client name (off by default)
- Write prevention at three independent layers, plus the cursor protocol:
  1. Application: only `SELECT` / `WITH` statements accepted
  2. Session: every connection sets `default_transaction_read_only=on`
  3. PostgreSQL: every query runs inside a `READ ONLY` transaction that is always rolled back
  4. Queries run as `DECLARE CURSOR` over the extended protocol, so PostgreSQL refuses
     multi-statement input and data-modifying CTEs
- Standard security headers (`X-Frame-Options: DENY`, `nosniff`, `no-store`, HSTS behind TLS)
- Network isolation via K8s ingress IP allowlist

For production deployments, three additional hardening steps are strongly recommended:
point the server at a **read replica**, connect as a **dedicated read-only role**, and
expose only **sanitised views** that omit sensitive columns (OAuth tokens, secrets JSONB,
PII). → [Database security hardening guide](docs/database-security.md)
