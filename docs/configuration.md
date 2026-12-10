# Configuration reference

The server reads one YAML file, passed with `-c <path>` (default `configs/mcp-config.yaml`).
There are no per-setting environment variables: every setting is a key in this file.

- **Docker image:** the image runs `/usr/local/bin/app -c /mcp-config.yaml` and contains no
  config of its own. Mount your file at `/mcp-config.yaml`; without it the container exits
  with `cannot load config file`:

  ```bash
  docker run -p 8080:8080 \
      -v $(pwd)/mcp-config.yaml:/mcp-config.yaml:ro \
      greencoda/mcp-postgres:latest
  ```

  Start from [`configs/mcp-config.tpl.yaml`](../configs/mcp-config.tpl.yaml), and for a real
  deployment set `app.releaseStage: "production"` (puts gin in release mode) and replace the
  example `auth.clients`.
- **Local development:** `just init-configs` copies the same template to
  `configs/mcp-config.yaml` (git-ignored) with plain values for the local docker compose
  database.
- **Secrets:** any string value may reference an environment variable as `${VAR}` or
  `${VAR:default}`, so a mounted file can stay free of credentials, e.g.
  `password: "${DB_PASSWORD}"` with `-e DB_PASSWORD=...`. References are expanded after the
  YAML is parsed, so secrets containing quotes, colons or `#` are taken literally. A variable
  set to an empty string expands to the empty string, not to the default. The file holds the
  database password and the client secrets unless you reference them this way, so keep it out
  of git and mount it read-only (on Kubernetes, from a Secret).

## Config file keys

| YAML key | Required | Default | Description |
|---|---|---|---|
| `database.url` | yes | — | Database URL. Accepts a libpq URL (`postgres://host:5432/mydb?sslmode=require`), a libpq key/value string, or a JDBC URL (`jdbc:postgresql://host:5432/mydb?sslmode=require`). See [Database URL](#database-url). |
| `database.user` | yes* | — | PostgreSQL username. *Optional if the user is in `database.url`; when set, it overrides it. |
| `database.password` | yes* | — | PostgreSQL password. *Optional if the password is in `database.url`; when set, it overrides it. |
| `database.maxConns` | no | `20` | Maximum pool connections per pod |
| `database.minConns` | no | `5` | Idle connections the pool keeps open |
| `database.schema` | no | `public` | Schema that `list_tables` and `describe_table` inspect. When not `public`, also add `currentSchema=<schema>` (JDBC) or `search_path=<schema>` (libpq) to `database.url`; otherwise `query_database` cannot find the tables, since `list_tables` reports them without a schema prefix. |
| `auth.clients` | yes, unless `auth.jwksURI` is set | — | Named API key / OAuth clients, each with a `clientSecret` and optional `clientID` and `redirectURI`. See [Clients](#clients). Startup fails if there are none and no JWKS endpoint is configured, or a client has a blank secret. |
| `oauth.secret` | yes in production | random per process | Secret that seals OAuth authorization codes, access tokens and dynamic client IDs. At least 32 bytes and identical on every replica. See [OAuth secret](#oauth-secret). |
| `query.allowedTables` | no | `*` | Comma-separated table/view allowlist for `list_tables` and `describe_table`; `*` = all tables the DB user can see. **Does not restrict `query_database`**; see [below](#queryallowedtables). |
| `query.customInstructionsFile` | no | — | Path to a plain-text or markdown file with schema/domain notes. Content is appended to `query_guidelines` output under a `SCHEMA NOTES:` section so AI agents understand your data model from the first call. Mount the file into the container via `-v`. Startup fails fast if the path is set but the file is unreadable. |
| `auth.jwksURI` | no | — | JWKS endpoint URL for validating JWTs issued by the MCP gateway, e.g. `https://<gateway-host>/.well-known/jwks.json`. When set, a valid MCP gateway JWT is accepted as an additional auth method alongside API keys and OAuth tokens. Leave unset to disable. |
| `auth.jwksVerifyClaims` | no | `false` | When `true`, the identity extracted from an MCP gateway JWT (`user.email` or `user._id`) must also match a `clientID` in `auth.clients`. Useful for restricting gateway access to a known set of users. When `false`, any JWT with a valid signature is accepted. Only relevant when `auth.jwksURI` is set. |
| `auth.jwtClientIDClaims` | no | `user.email,user._id` | Comma-separated JWT claim paths, tried in order, that give the client identity. Dot notation addresses nested claims, e.g. `user.email`. The first non-blank string wins; a non-string value at any listed path rejects the token. Only relevant when `auth.jwksURI` is set. |
| `query.logQueries` | no | `false` | Log every `query_database` call at INFO level with the client name, a short SQL hash and a summary in which string literals and numbers are replaced by `?` (truncated to 200 characters). |
| `query.timeoutSeconds` | no | `50` | Per-query timeout in seconds, enforced by PostgreSQL as `statement_timeout`. Queries that exceed it are cancelled and the tool returns an error. |
| `server.cors.allowedOrigins` | no | `https://claude.ai` | Comma-separated browser origins allowed to call the server. Empty disables CORS handling. |
| `server.cors.maxAge` | no | `1h` | How long browsers may cache the CORS preflight response |
| `app.releaseStage` | no | `local` | Release stage; `production` puts gin in release mode |
| `app.logSettings.level` | no | `info` | Log level (`debug`, `info`, `warn`, `error`) |
| `app.logSettings.format` | no | `json` | Log format, `json` (zerolog) or `text` |

Further keys:

| YAML key | Default | Description |
|---|---|---|
| `query.maxRows` | `1000` | Maximum rows returned per query |
| `oauth.codeTTL` | `5m` | Authorization code lifetime |
| `oauth.tokenTTL` | `1h` | Access token lifetime |
| `oauth.dynamicClientTTL` | `24h` | Lifetime of a dynamically registered client ID |
| `server.port` | `8080` | HTTP port |
| `server.shutdownTimeout` | `90s` | How long in-flight requests may run after SIGTERM |
| `database.connectTimeout` | `10s` | Timeout for opening a connection, used when `database.url` has no `connect_timeout`. |
| `database.maxConnLifetime` | `30m` | Connections are recycled after this age |
| `database.maxConnIdleTime` | `5m` | Idle connections above `minConns` are closed after this |
| `database.healthCheckPeriod` | `1m` | How often idle connections are checked |
| `app.logSettings.logServiceCalls` | `false` | Log every HTTP request (gin access log) |

Durations use Go syntax (`30s`, `5m`, `1h`).

---

## Database URL

`database.url` accepts three forms:

| Form | Example |
|---|---|
| libpq URL | `postgres://my-replica.host:5432/mydb?sslmode=verify-full&search_path=app` |
| libpq key/value | `host=my-replica.host port=5432 dbname=mydb sslmode=require` |
| JDBC URL | `jdbc:postgresql://my-replica.host:5432/mydb?sslmode=require&currentSchema=app` |

JDBC parameters are translated to their libpq equivalents:

| JDBC parameter | Becomes |
|---|---|
| `currentSchema` | `search_path` |
| `ApplicationName` | `application_name` (defaults to the app name, `mcp-postgres`) |
| `connectTimeout` | `connect_timeout` (takes precedence over `database.connectTimeout`) |
| `ssl=true` (without `sslmode`) | `sslmode=require` |
| `sslmode`, `sslrootcert`, `sslcert`, `sslkey`, `sslpassword`, `user`, `password` | passed through |

Any other JDBC-only parameter is dropped and logged at startup as
`ignoring JDBC-only parameters in database URL`.

### TLS to Amazon RDS

The image adds the Amazon RDS `eu-west-1` CA bundle to the system trust store and also keeps it
at `/etc/ssl/rds/eu-west-1-bundle.pem`. For full certificate verification use either:

```yaml
database:
  url: "postgres://my-db.xxxx.eu-west-1.rds.amazonaws.com:5432/mydb?sslmode=verify-full"
  # or, with an explicit CA file:
  # url: "postgres://my-db.xxxx.eu-west-1.rds.amazonaws.com:5432/mydb?sslmode=verify-full&sslrootcert=/etc/ssl/rds/eu-west-1-bundle.pem"
```

`sslmode=require` encrypts the connection without verifying the server certificate.

---

## Authentication

The server supports three auth methods simultaneously on `/mcp`. All share the same
`auth.clients`. A request is authenticated with `Authorization: Bearer <credential>`, tried
in this order: (1) a configured client's `clientSecret`, (2) an OAuth access token issued by `/token`,
(3) an MCP gateway JWT (only when `auth.jwksURI` is set). A failed request gets
`401 {"error":"Unauthorized"}` with a
`WWW-Authenticate: Bearer realm="MCP", resource_metadata=".../.well-known/oauth-protected-resource"`
header, which MCP clients use to discover the OAuth endpoints.

### Clients

```yaml
auth:
  clients:
    alice:
      clientID: "alice@example.com"
      clientSecret: "paste-output-of-openssl-rand-hex-32"
      redirectURI: "https://claude.ai/"
    bob:
      clientID: "bob@example.com"
      clientSecret: "paste-output-of-openssl-rand-hex-32"
    reports:
      clientSecret: "paste-output-of-openssl-rand-hex-32"
```

- Each key under `clients` is a human-readable **client name** used in logs and metrics.
- `clientSecret` (required) is the Bearer token clients send in the
  `Authorization: Bearer <secret>` header, and the OAuth client secret. A blank secret fails
  startup.
- `clientID` identifies the owner and is the OAuth client ID. Clients without a `clientID`
  work as API keys only.
- `redirectURI` (optional) is a prefix that OAuth redirect URIs for that client must start
  with. Without it, any redirect URI is accepted for that client.
- Secrets are compared in constant time (`crypto/subtle`) to prevent timing attacks.
- Clients are read **once at startup**: adding, removing or rotating one needs a restart (on
  Kubernetes, roll the Deployment).
- To keep the secrets out of the file, reference environment variables:
  `clientSecret: "${ALICE_SECRET}"`.

### 1: Bearer API key

The simplest method: send `Authorization: Bearer <clientSecret>` on every request. Used by
Claude Code, Cursor and Windsurf.

### 2: OAuth 2.0 (authorization code + PKCE)

Used by Claude Desktop, GitHub Copilot and ChatGPT Desktop. The server has a built-in
authorization server; no extra infrastructure is needed.

| Endpoint | Purpose |
|---|---|
| `GET /.well-known/oauth-protected-resource` | RFC 9728 resource metadata |
| `GET /.well-known/oauth-authorization-server` | RFC 8414 server metadata |
| `POST /register` | RFC 7591 dynamic client registration |
| `GET /authorize` | Auto-approves configured clients; shows a login form to dynamic clients |
| `POST /authorize` | Processes the login form |
| `POST /token` | Exchanges code + `code_verifier` for an access token |

Only `response_type=code`, `grant_type=authorization_code` and `code_challenge_method=S256`
are supported. The metadata advertises `token_endpoint_auth_methods_supported`:
`client_secret_post`, `client_secret_basic`, `none`. Token responses carry
`Cache-Control: no-store`. Access tokens start with `mcpt_` and expire after 1 hour; clients
re-run the flow when they expire. The server honours `X-Forwarded-Proto/-Host/-Port` from
private or loopback peers (the ingress), so the metadata advertises the public `https://` URL.

There are two kinds of OAuth client:

- **Configured clients** (`clientID` + `clientSecret` under `auth.clients`). `/authorize`
  auto-approves them (subject to the `redirectURI` prefix), and at `/token` they **must**
  authenticate with their client secret, either as the `client_secret` form field or with
  HTTP Basic auth using the client ID as username. A PKCE-only token request for a configured
  client is rejected with `invalid_client`.
- **Dynamically registered clients**. Any client can `POST /register` with `redirect_uris`
  (at most 10, totalling at most 4096 characters) and receives a `client_id` (prefix `mcpd_`)
  with no secret. At `/authorize` the user sees a login form and must enter a configured
  client's ID and secret; the client then redeems the code with PKCE alone. Redirect
  URIs must match a registered one exactly. Registrations expire after 24 hours, after which
  the client registers again.

Tokens issued through the login form are attributed to the `dynamic` client name in metrics.

### OAuth secret

Authorization codes (`mcpc_`), access tokens (`mcpt_`) and dynamic client IDs (`mcpd_`) are not
stored anywhere. Each is a self-contained value sealed with AES-256-GCM under a key derived
(HKDF-SHA256) from `oauth.secret`, so any replica with the same secret can verify what
another replica issued, and nothing is lost on restart.

- Generate it with `openssl rand -base64 48` and store it in a Kubernetes Secret.
- It must be **at least 32 bytes**; startup fails if it is set but shorter.
- It must be **identical on every replica**.
- If it is empty, each process generates a random secret and logs a warning. That is fine for
  a single local instance only: OAuth tokens, codes and dynamic client IDs then stop working
  on restart and are not valid on other replicas.
- **Rotating it revokes** every outstanding OAuth access token, authorization code and
  dynamic registration; OAuth clients have to authenticate again. API keys and JWTs are
  unaffected.

Trade-offs of the stateless design:

- An authorization code is single-use **per replica** (used codes are remembered in memory
  until they expire). Replaying a code on another replica within its 5-minute lifetime would
  still require the PKCE `code_verifier` and, for configured clients, the client secret.
- Access tokens cannot be revoked individually; they expire after 1 hour. To revoke all of
  them at once, rotate `oauth.secret`. To lock a user out, remove their entry from `auth.clients`
  and restart; their existing OAuth token expires within the hour.

### 3: MCP gateway JWT (JWKS)

For deployments behind the MCP gateway. When the gateway is configured
with `authJwt: true`, it forwards a signed JWT in the `Authorization: Bearer`
header. Set `auth.jwksURI` to the JWKS endpoint to enable verification:

```yaml
auth:
  jwksURI: "https://<gateway-host>/.well-known/jwks.json"
```

Only asymmetric algorithms (RS256/384/512, ES256/384/512, PS256/384/512) are accepted, with
60 seconds of clock-skew leeway. The JWKS is refreshed in the background; an unreachable JWKS
endpoint at startup is not fatal.

Identity is the first non-blank string among the claim paths in `auth.jwtClientIDClaims`,
tried in order. The default is `user.email,user._id`; nested claims use dot notation. A
non-string value at any listed path rejects the token.
No `auth.clients` entry is required for JWT-authenticated users by default; they are labelled
`jwt` in metrics. To restrict access to a known set of users, set `auth.jwksVerifyClaims: "true"`:
the JWT's email/id must then match a `clientID` in `auth.clients`, and the request is
attributed to that entry's client name.

### On Kubernetes

The config file holds the client secrets, so store the whole `mcp-config.yaml` as a Secret
(or keep the secrets in a Secret and reference them as `${VAR}`). See
[deploying.md](deploying.md) for the full Secret and volume setup.

---

## query.allowedTables

- Unset or `*`: no app-level filter; DB grants are the only control.
- `mcp_providers,mcp_accounts`: `list_tables` only returns those tables, and `describe_table`
  rejects any other name with a `VALIDATION_ERROR` (counted in `mcp_tool_rejected_total`).

**`query.allowedTables` does not restrict `query_database`.** The SQL is passed to PostgreSQL
as-is, so an agent can still read any table or view the DB role has `SELECT` on, whether or
not it is in the allowlist. Treat the allowlist as a discovery filter, and use PostgreSQL
grants as the real access boundary (see [database-security.md](database-security.md)).

---

## Custom instructions

`query.customInstructionsFile` lets you embed schema-specific knowledge into every AI
session without repeating yourself. The file content is appended to the `query_guidelines`
tool response under a `SCHEMA NOTES:` heading, which AI agents read at the start of the
recommended workflow.

**Example `instructions.md`:**

```markdown
- `subscriptions` is the main fact table. Always filter by `status = 'active'` unless
  looking at historical data.
- `events` is append-only and very large; always add a `created_at` range filter.
- To find a customer's active plan, join `subscriptions → plans` on `plan_id`.
- Avoid joining `users` and `events` directly; go through `sessions` instead.
- `provider_id` is a UUID stored as text; cast with `::uuid` when comparing.
```

**Docker:**

Set `query.customInstructionsFile: "/run/config/instructions.md"` in the config, then mount
the file:

```bash
docker run ... \
  -v $(pwd)/mcp-config.yaml:/mcp-config.yaml:ro \
  -v $(pwd)/instructions.md:/run/config/instructions.md:ro \
  greencoda/mcp-postgres:latest
```

**Kubernetes:** create a ConfigMap from the file and mount it (see [deploying.md](deploying.md) for the
full wiring):

```bash
kubectl create configmap mcp-my-service-instructions \
  --from-file=instructions.md=instructions.md \
  --namespace <your-namespace> \
  --dry-run=client -o yaml | kubectl apply -f -
```

The server reads the file once at startup. To update instructions, update the ConfigMap
and roll the Deployment (`kubectl rollout restart deployment/mcp-my-service`).

---

## Connection pool

The pgx pool is pre-configured for safety and medium concurrency:

| Setting | Default | Override |
|---|---|---|
| Max connections | `20` | `database.maxConns` |
| Min idle connections | `5` | `database.minConns` |
| `default_transaction_read_only` | `on` | — |
| Connect timeout | `10s` | `database.connectTimeout` |
| Max connection lifetime | `30m` | `database.maxConnLifetime` |
| Max connection idle time | `5m` | `database.maxConnIdleTime` |
| Health check period | `1m` | `database.healthCheckPeriod` |

Connections are opened lazily: the server starts even if the database is unreachable (it logs
a warning, and `/actuator/health` reports `DOWN`). Total connections across a deployment are
`replicas × database.maxConns`; reduce the pool size if the database's `max_connections` is tight.

`default_transaction_read_only=on` is set on every session as a second line of defence: writes
are refused by PostgreSQL even if a query somehow bypasses the SQL check. Each query
additionally runs in its own `READ ONLY` transaction that is always rolled back, with
`statement_timeout` set to `query.timeoutSeconds`.

---

## CORS

Browser-based clients (for example claude.ai) call the server cross-origin. CORS is enabled
for the origins in `server.cors.allowedOrigins` (default `https://claude.ai`), allowing
`GET`, `POST`, `DELETE` and `OPTIONS` with the `Authorization`, `Content-Type` and MCP headers.
Set it to an empty string to disable CORS handling.
