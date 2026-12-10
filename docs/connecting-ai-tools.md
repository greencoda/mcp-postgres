# Connecting AI Tools to mcp-postgres

This guide covers setup for every supported AI tool. All tools connect to the same
server; the only difference is the auth method.

| Tool | Auth method |
|---|---|
| [Claude Code](#claude-code) | Bearer API key |
| [Claude Desktop](#claude-desktop) | OAuth 2.0 (authorization code + PKCE) |
| [GitHub Copilot](#github-copilot) | OAuth 2.0 (authorization code + PKCE) |
| [ChatGPT Desktop](#chatgpt-desktop) | OAuth 2.0 (authorization code + PKCE) |
| [Cursor](#cursor) | Bearer API key |
| [Windsurf](#windsurf) | Bearer API key |

**Prerequisites**: the server is running and you have a client entry in `mcp-config.yaml`:
```yaml
auth:
  clients:
    alice:
      clientID: "alice@example.com"
      clientSecret: "your-strong-secret"
```
Use `openssl rand -hex 32` to generate a strong secret.

### How OAuth works with this server

OAuth tools can connect in one of two ways. Pick whichever your tool supports:

1. **Client ID + Client Secret** (configured client). Enter both the `clientID` and the
   `clientSecret` from `auth.clients` in the tool's OAuth settings. The browser step is
   approved automatically, and the tool authenticates with the secret when it fetches the
   token. **The Client Secret is required**: a configured client that
   only sends its Client ID is rejected at `/token` with `invalid_client`.
2. **No client credentials** (dynamic registration). Leave the OAuth Client ID/Secret fields
   empty. The tool registers itself with the server (`POST /register`), then opens a browser
   page titled **Authorize MCP Access** where you enter your configured `clientID` and
   `clientSecret`. Use this for tools that cannot store a client secret.

Either way the tool receives an access token valid for 1 hour and repeats the flow when it
expires. Dynamic registrations expire after 24 hours, after which the tool must register
again; if a dynamically registered tool starts failing with `invalid_client`, remove and
re-add the connector.

If your client entry has a `redirectURI`, the tool's OAuth callback URL must start with
it (e.g. `https://claude.ai/` for Claude Desktop and claude.ai).

---

## Claude Code

Claude Code (CLI) authenticates with a Bearer token passed as a header.

### Install

```bash
# macOS / Linux / WSL
curl -fsSL https://claude.ai/install.sh | bash

# macOS via Homebrew (manual updates: brew upgrade claude-code)
brew install --cask claude-code

# Windows PowerShell
irm https://claude.ai/install.ps1 | iex
```

Verify:
```bash
claude doctor
```

### Register the server (one-time)

```bash
claude mcp add my-db \
  --transport http https://mcp-my-db.example.com/mcp \
  --header "Authorization: Bearer <clientSecret>"
```

### Use it

```bash
claude
> What tables are available?
> Describe the mcp_accounts table.
> How many active subscriptions are there right now?
> Show me the top 10 accounts by number of subscriptions.
```

One-liner mode (no interactive session):

```bash
claude -p "Using the my-db MCP, how many accounts were created this month?"
```

### Manage

```bash
claude mcp list                  # list registered servers
claude mcp remove my-db          # remove
```

---

## Claude Desktop

Claude Desktop requires OAuth 2.0 for remote MCP servers. The built-in authorization server
handles this; no extra infrastructure is needed.

### Install

| Platform | Method |
|---|---|
| macOS | `brew install --cask claude` |
| Windows | Download installer from [claude.ai/download](https://claude.ai/download) |

### Connect

In Claude Desktop → **Settings → Connectors → Add custom connector**:

![Claude Desktop: Add custom connector](images/claude-desktop.png)

Fill in:
- **Remote MCP server URL**: `https://mcp-my-db.example.com/mcp`
- **Advanced settings → OAuth Client ID**: the `clientID` from `auth.clients`
- **Advanced settings → OAuth Client Secret**: the `clientSecret` from `auth.clients`

Claude Desktop opens a browser, completes the OAuth flow, and connects.

Alternatively, leave both advanced settings empty. Claude Desktop then registers itself
dynamically and the browser shows the **Authorize MCP Access** form, where you enter your
configured `clientID` and `clientSecret`.

Access tokens expire after 1 hour (default); Claude Desktop re-runs the flow when needed.

### Use it

Open Claude Desktop and start a new conversation. The MCP tools appear automatically.

```
> What tables are available in the database?
> Show me the last 5 accounts created.
```

---

## GitHub Copilot

GitHub Copilot supports remote MCP servers via OAuth 2.0 in both the CLI and VS Code
extension.

### Install

| Tool | Method |
|---|---|
| VS Code extension | Install **GitHub Copilot** from the [VS Code Marketplace](https://marketplace.visualstudio.com/items?itemName=GitHub.copilot) |
| Copilot CLI | `brew install --cask copilot-cli` |

### Connect (VS Code extension)

1. Open VS Code with the GitHub Copilot extension installed
2. Open the Copilot Chat panel → click the **Tools** icon → **Add MCP Server**
3. Select **HTTP (Server-Sent Events or Streamable HTTP)**
4. Enter the server URL: `https://mcp-my-db.example.com/mcp`
5. When prompted for auth, select **OAuth** and enter:
   - **Client ID**: the `clientID` from `auth.clients`
   - **Client Secret**: the `clientSecret` from `auth.clients`

If VS Code registers the client dynamically instead of asking for credentials, the browser
shows the **Authorize MCP Access** form; enter your configured client credentials there.

### Connect (Copilot CLI)

Add to `~/.copilot/mcp-config.json`:

```json
{
  "mcpServers": {
    "my-db": {
      "type": "http",
      "url": "https://mcp-my-db.example.com/mcp",
      "headers": {
        "Authorization": "Bearer <clientSecret>"
      },
      "tools": [
        "*"
      ],
      "oauth": {
        "clientId": "<clientID>",
        "clientSecret": "<clientSecret>"
      }
    }
  }
}
```

### Use it

In VS Code Copilot Chat:
```
@my-db What tables are available?
@my-db How many accounts were created this week?
```

---

## ChatGPT Desktop

ChatGPT Desktop supports remote MCP servers via OAuth 2.0.

### Install

| Platform | Method |
|---|---|
| macOS | `brew install --cask chatgpt` |
| Windows | Download installer from [openai.com/chatgpt/desktop](https://openai.com/chatgpt/desktop/) |

### Connect

1. Open ChatGPT Desktop → **Settings** → **Connected Apps**
2. Click **Add MCP server** (or **Connect a custom tool**)
3. Enter:
   - **Server URL**: `https://mcp-my-db.example.com/mcp`
   - **OAuth Client ID**: the `clientID` from `auth.clients`
   - **OAuth Client Secret**: the `clientSecret` from `auth.clients`
4. ChatGPT completes the OAuth flow and connects

### Use it

Start a new conversation. ChatGPT auto-discovers the available tools:

```
> What tables are in the database?
> Query the top 10 accounts by subscriptions.
```

---

## Cursor

Cursor authenticates with a Bearer token via a JSON config file.

### Install

| Platform | Method |
|---|---|
| macOS | `brew install --cask cursor` |
| Windows / Linux | Download from [cursor.com](https://www.cursor.com/) |

### Connect

Add to `.cursor/mcp.json` in your project root, or `~/.cursor/mcp.json` globally:

```json
{
  "mcpServers": {
    "my-db": {
      "type": "http",
      "url": "https://mcp-my-db.example.com/mcp",
      "headers": {
        "Authorization": "Bearer <clientSecret>"
      },
      "tools": [
        "*"
      ]
    }
  }
}
```

Restart Cursor. The MCP server appears in the Cursor settings under **Tools**.

### Use it

In Cursor's AI chat (Cmd+L / Ctrl+L):

```
> What tables are available in my-db?
> Using my-db, show me the accounts created in the last 7 days.
```

---

## Windsurf

Windsurf authenticates with a Bearer token via a JSON config file.

### Install

| Platform | Method |
|---|---|
| macOS | `brew install --cask windsurf` |
| Windows / Linux | Download from [windsurf.com](https://windsurf.com/) |

### Connect

Add to `~/.codeium/windsurf/mcp_config.json`:

```json
{
  "mcpServers": {
    "my-db": {
      "serverUrl": "https://mcp-my-db.example.com/mcp",
      "headers": {
        "Authorization": "Bearer <clientSecret>"
      }
    }
  }
}
```

Restart Windsurf. The server is listed under **Cascade → MCP Servers**.

### Use it

In the Cascade panel:

```
> Using my-db, how many active subscriptions are there?
> List the 5 most recently updated accounts from my-db.
```

---

## Key rotation

Clients are read once at startup, so rotating a credential needs a restart:

1. Add the new `clientSecret` to `auth.clients` (or update it in place)
2. Restart the server (on Kubernetes, update the config Secret and
   `kubectl rollout restart` the Deployment; see [deploying.md](deploying.md#key-rotation-needs-a-rollout))
3. Update your AI tool's configuration with the new value (for OAuth tools, the Client Secret)

---

## Troubleshooting

Problem | Fix
--- | ---
`401 Unauthorized` | the secret doesn't match any entry in `auth.clients`
OAuth flow fails with `invalid_client` | The tool sent only a Client ID (enter the Client Secret too, or clear both fields to use the login form), or its dynamic registration expired (remove and re-add the connector)
OAuth flow fails with `redirect_uri does not match registered URI` | The tool's callback URL does not start with the `redirectURI` prefix in `auth.clients`; fix or remove that field
Login form says "Invalid credentials" | The client ID / secret entered don't match an `auth.clients` entry that has a `clientID`
OAuth works, then fails after a deploy or on some requests | `oauth.secret` is unset or differs between replicas; set the same value on every pod
MCP gateway JWT rejected | Check `auth.jwksURI` is configured; if `auth.jwksVerifyClaims` is `true`, ensure the JWT `user.email` matches a `clientID` in `auth.clients`
No tools visible | Restart the AI tool; MCP tools are discovered at startup
Server unreachable | Check the URL, port, and that the container is running (`docker ps`)
Tool returns empty results | Check `query.allowedTables`, `database.schema`, and DB user grants
