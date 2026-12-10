# Deploying a new instance on Kubernetes

Use an existing deployment as your starting point.

The image (`docker/Dockerfile`) is a static Go binary on `alpine:3.24.3`, running as UID/GID
`10100`, listening on port `8080`, with no config of its own: you mount `mcp-config.yaml` at `/mcp-config.yaml` (Step 4). It
needs no writable filesystem. Build it locally with
`just docker-build`.

---

## Step 1: Write the config file

Create `mcp-config.yaml` (start from [`configs/mcp-config.tpl.yaml`](../configs/mcp-config.tpl.yaml)).
It holds the database credentials, the OAuth secret and one `auth.clients` entry per client that
will connect to this MCP server:

```yaml
app:
  releaseStage: "production"

database:
  url: "postgres://<your-db-host>:5432/<your-db-name>?sslmode=verify-full"
  user: "<your-db-user>"
  password: "<db-password>"

query:
  allowedTables: "<your-tables-or-views>"

auth:
  clients:
    claude-code:
      clientID: "example.user@example.com"
      clientSecret: "a-long-random-secret"
    support:
      clientID: "team@example.com"
      clientSecret: "another-long-secret"

oauth:
  secret: "<output of: openssl rand -base64 48>"
```

Generate strong random client secrets:

```bash
openssl rand -hex 32
```

See [configuration.md](configuration.md#config-file-keys) for every key, and
[Clients](configuration.md#clients) for the optional `redirectURI` field and API-key-only
entries.

---

## Step 2: Create the Kubernetes Secret

The file contains credentials, so store it as a Secret, not a ConfigMap:

```bash
kubectl create secret generic mcp-my-service-config \
  --from-file=mcp-config.yaml=mcp-config.yaml \
  --namespace <your-namespace> \
  --dry-run=client -o yaml | kubectl apply -f -
```

The `--dry-run=client -o yaml | kubectl apply -f -` pattern creates **or updates** the
Secret. Keep `mcp-config.yaml` out of git.

To keep individual values in their own Secret instead, write `${VAR}` in the file (for example
`password: "${DB_PASSWORD}"`) and feed the variable from a `secretKeyRef` env entry; see
[configuration.md](configuration.md).

### The OAuth secret

`oauth.secret` seals the OAuth authorization codes, access tokens and dynamic client IDs
the server issues, so every replica can verify them without shared storage.

- It must be at least 32 bytes; startup fails otherwise.
- All replicas get the same value because they mount the same Secret. Keep the existing value
  when you edit the file; generating a new one signs everyone out.
- Changing it signs out every OAuth user (Claude Desktop, Copilot, ChatGPT): their access
  tokens and dynamic registrations become invalid and they re-authenticate. API keys and
  gateway JWTs are unaffected. Rotate it deliberately, e.g. after a suspected leak.

### Key rotation (needs a rollout)

Clients are read once at startup. After changing `auth.clients`, update the Secret and roll
the Deployment:

```bash
kubectl create secret generic mcp-my-service-config \
  --from-file=mcp-config.yaml=mcp-config.yaml \
  --namespace <your-namespace> \
  --dry-run=client -o yaml | kubectl apply -f -
kubectl rollout restart deployment/mcp-my-service -n <your-namespace>
```

With two or more replicas the rollout is rolling, so requests keep being served.

---

## Step 3: (Optional) Add custom instructions

If your schema needs explanation (which tables to filter, how to join things, what
columns mean), create a plain-text or markdown file and mount it into the deployment.
The AI will read it at the start of every session via `query_guidelines`.

```bash
# Create the ConfigMap from your instructions file
kubectl create configmap mcp-my-service-instructions \
  --from-file=instructions.md=instructions.md \
  --namespace <your-namespace> \
  --dry-run=client -o yaml | kubectl apply -f -
```

Then mount the ConfigMap in the manifest (Step 4) and set `query.customInstructionsFile` in
`mcp-config.yaml` to the mounted path. See [configuration.md](configuration.md)
for a full example and format guidance.

The file is read once at startup (and startup fails if it is configured but unreadable). To
update instructions without an image rebuild, update the ConfigMap and roll the Deployment:

```bash
kubectl rollout restart deployment/mcp-my-service -n <your-namespace>
```

---

## Step 4: Adapt the manifest

Replace these placeholders in your manifest and in `mcp-config.yaml` (Step 1):

| Placeholder | Replace with |
|---|---|
| `<your-service-name>` | your service name, e.g. `mcp-my-service` |
| `<your-namespace>` | your target namespace, e.g. `my-team-prod` |
| `<your-hostname>` | your ingress hostname, e.g. `mcp-my-service.example.com` |
| `<your-db-host>` | your read-replica hostname |
| `<your-db-name>` | your database name |
| `<your-db-user>` | your read-only PostgreSQL username |
| `<your-tables-or-views>` | comma-separated tables/views to expose, or remove `query.allowedTables` entirely |
| `<your-cidr-ranges>` | comma-separated CIDR ranges for the ingress IP allowlist |
| `<commit-sha>` | current Git SHA for traceability |

Also update the Ingress `whitelist-source-range` annotation to the CIDR ranges that
should be allowed to reach your deployment.

For an Amazon RDS database in `eu-west-1`, use `sslmode=verify-full` in `database.url`; the RDS CA
bundle is already in the image's trust store (also at `/etc/ssl/rds/eu-west-1-bundle.pem` for
an explicit `sslrootcert`).

Your manifest needs the config Secret volume and mount:

```yaml
volumes:
  - name: config
    secret:
      secretName: mcp-my-service-config          # ← must match the secret name above
      defaultMode: 0440
```

```yaml
volumeMounts:
  - name: config
    mountPath: /mcp-config.yaml
    subPath: mcp-config.yaml
    readOnly: true
```

Note that a `subPath` mount does not pick up Secret updates in a running pod; that is fine here
because changes need a rollout anyway.

### Replicas, probes and shutdown

- `replicas: 2` works without sticky sessions: MCP requests are stateless and OAuth tokens
  are verifiable on any pod that shares `oauth.secret`.
- Liveness and readiness probes use `/actuator/health/liveness` and
  `/actuator/health/readiness`. Neither checks the database, so a database outage does not
  restart pods or remove every replica from the Service at once. `/actuator/health` does ping
  the database and returns `503` when it is unreachable; use it for monitoring.
- On `SIGTERM` the server stops accepting connections and waits up to 90 s
  (`server.shutdownTimeout`) for in-flight requests. With the 15 s `preStop` sleep, that is
  105 s, so set `terminationGracePeriodSeconds` to at least 120. Keep the shutdown
  timeout above `query.timeoutSeconds`.

---

## Step 5: Apply the manifest

```bash
kubectl apply -f mcp-my-service.yaml
```

Check rollout status:

```bash
kubectl rollout status deployment/mcp-my-service -n <your-namespace>
```

Verify the health endpoint (no auth required):

```bash
curl https://<your-hostname>/actuator/health
```

If your Ingress only routes `/mcp` and the OAuth paths, this works from outside the
cluster only if you add a route for it; otherwise use
`kubectl port-forward deployment/mcp-my-service 8080:8080 -n <your-namespace>` and
`curl http://localhost:8080/actuator/health`. Check the logs for a
`oauth.secret is not set` warning; if you see it, the Secret wiring is missing.

---

## Step 6: Connect Claude Code

```bash
# Replace the URL and key with your own, and make sure you are on the VPN if needed
claude mcp add my-service \
  --transport http https://<your-hostname>/mcp \
  --header "Authorization: Bearer <clientSecret-from-mcp-config.yaml>"
```

→ See [connecting-ai-tools.md](connecting-ai-tools.md) for setup and query examples.
