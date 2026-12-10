# Database security hardening

These are optional but strongly recommended practices before exposing a production
PostgreSQL database through the MCP server. None of them are required for the server
to run, but together they form a defence-in-depth posture for production workloads.

The server already prevents writes on its own (SQL must start with `SELECT`/`WITH`, sessions
default to read-only, every query runs in a `READ ONLY` transaction that is always rolled back,
and queries are wrapped in a cursor that PostgreSQL refuses for multi-statement input and
data-modifying CTEs). What it cannot do is decide **which data** an agent may read: that is
determined by the grants of the database role it connects as. The steps below are about that.

---

## 1: Point the server at a read replica

Configure `database.url` to target a **read replica** rather than the primary database.

```yaml
database:
  url: "postgres://my-replica.host:5432/mydb?sslmode=require"
```

(The `jdbc:postgresql://...` form is still accepted; see
[configuration.md](configuration.md#database-url).)

Benefits:
- **Zero impact on primary write traffic**: replica I/O is fully isolated from your
  application's writes
- **Blast-radius reduction**: even a runaway or long-running query can only slow down
  the replica, never the primary
- **Cost**: replicas are typically cheaper than primaries on managed services and
  contribute nothing to primary CPU/IO pressure

All major managed PostgreSQL services support read replicas:

| Provider | Product |
|---|---|
| Azure | [Flexible Server read replicas](https://learn.microsoft.com/azure/postgresql/flexible-server/concepts-read-replicas) |
| AWS | [RDS read replicas](https://aws.amazon.com/rds/features/read-replicas/) |
| GCP | [Cloud SQL read replicas](https://cloud.google.com/sql/docs/postgres/replication/create-replica) |

The MCP server sets `default_transaction_read_only=on` on every connection and runs each query
in a `READ ONLY` transaction, so pointing it at a hot-standby replica works without any
additional configuration.

---

## 2: Create a dedicated read-only PostgreSQL role

Never connect with a superuser, database owner, or application write user. Create a
dedicated role with the minimum privileges the MCP server actually needs.

```sql
-- Create the role
CREATE ROLE mcp_agent_user WITH LOGIN PASSWORD 'use-a-strong-random-password';

-- Allow it to connect to the database
GRANT CONNECT ON DATABASE mydb TO mcp_agent_user;

-- Allow it to resolve names in the schema
GRANT USAGE ON SCHEMA public TO mcp_agent_user;

-- Grant SELECT only on the sanitised views you create in Step 3
GRANT SELECT ON mcp_accounts, mcp_subscriptions TO mcp_agent_user;
-- Do NOT grant on base tables, only on the mcp_* views
```

The three grants form the minimum viable access surface:

| Grant | Why |
|---|---|
| `CONNECT ON DATABASE` | Allows the role to open a connection at all |
| `USAGE ON SCHEMA` | Allows the role to resolve object names inside the schema |
| `SELECT ON <views>` | Allows the role to read the sanitised view data |

`list_tables` only reports tables and views the role has `SELECT` on
(`has_table_privilege`), so the agent's view of the schema matches the grants.

### Infrastructure as Code

If you manage database permissions with Terraform, use the
[`cyrilgdn/postgresql`](https://registry.terraform.io/providers/cyrilgdn/postgresql/latest/docs)
provider:

```hcl
resource "postgresql_role" "mcp_agent_user" {
  name     = "mcp_agent_user"
  login    = true
  password = var.mcp_agent_password  # inject from a secrets manager, never hard-code
}

resource "postgresql_grant" "mcp_agent_connect" {
  database    = var.db_name
  role        = postgresql_role.mcp_agent_user.name
  object_type = "database"
  privileges  = ["CONNECT"]
}

resource "postgresql_grant" "mcp_agent_schema_usage" {
  database    = var.db_name
  role        = postgresql_role.mcp_agent_user.name
  schema      = "public"
  object_type = "schema"
  privileges  = ["USAGE"]
}

resource "postgresql_grant" "mcp_agent_views" {
  database    = var.db_name
  role        = postgresql_role.mcp_agent_user.name
  schema      = "public"
  object_type = "table"
  objects     = ["mcp_accounts", "mcp_subscriptions"]  # your mcp_* views
  privileges  = ["SELECT"]
}
```

---

## 3: Create sanitised views

Create `mcp_`-prefixed views that expose only the columns agents actually need.
Grant the `mcp_agent_user` role SELECT **on the views only**, never on the
underlying base tables.

### Columns worth excluding

| Category | Examples |
|---|---|
| OAuth / session tokens | `access_token`, `refresh_token` |
| Provider secrets | JSONB columns that may contain API keys or credentials |
| PII embedded in audit columns | JSONB fields that store user name + email (e.g. `created_by`, `updated_by`) |
| Internal operation metadata | JSONB columns that may leak internal parameters or business logic |

### Example

Given a `subscriptions` table with sensitive columns:

```sql
CREATE OR REPLACE VIEW mcp_subscriptions AS
SELECT
    id,
    company_id,
    account_id,
    workspace_id,
    status,
    created_at,
    updated_at
FROM subscriptions;
-- Excluded: access_token, refresh_token   (live OAuth credentials)
--           provider_specific             (provider-internal JSONB; may contain secrets)
--           created_by, updated_by        (PII JSONB: user name + email)
```

Grant the role access to the view, not the table:

```sql
GRANT SELECT ON mcp_subscriptions TO mcp_agent_user;

-- Do NOT grant on the base table:
-- GRANT SELECT ON subscriptions TO mcp_agent_user;  ← leave this out
```

Use `COMMENT ON VIEW` and `COMMENT ON COLUMN` to document the views: `describe_table` returns
them as `table_comment` and `column_comment`, which helps agents write correct queries.

### query.allowedTables is not an access control

`query.allowedTables` limits what `list_tables` reports and which names `describe_table`
accepts:

```yaml
query:
  allowedTables: "mcp_providers,mcp_accounts,mcp_subscriptions"
```

It does **not** restrict `query_database`. The SQL is passed to PostgreSQL unchanged, so an
agent can still `SELECT` from any table or view the DB role has privileges on, even one that
is not in the allowlist. If the role is accidentally granted access to a base table later,
the allowlist will not stop queries against it.

Use the allowlist to keep discovery focused, and rely on the PostgreSQL grants from Steps 2
and 3 as the actual security boundary.

See [configuration.md](configuration.md) for the full configuration reference.

---

