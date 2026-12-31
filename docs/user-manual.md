# Tingly Box User Manual

**Tingly Box** is a high-performance LLM proxy providing a unified OpenAI-compatible API for hundreds of model providers.

---

## 1. Installation & Setup

### Method 1: npm / npx (Recommended)
Requires Node.js 18+.

Run one-shot with npx (fetches the release, restarts the server in the
background and opens the web UI):
```bash
npx -y tingly-box@latest
```

Or install globally, then manage the server explicitly:
```bash
npm install -g tingly-box
tb start    # background by default; pass --no-daemon for foreground
```

The binary for your platform is an npm package too (`@tingly-dev/tingly-box-linux-x64`,
`@tingly-dev/tingly-box-darwin-arm64`, …), installed automatically alongside
`tingly-box`. Nothing is fetched from GitHub, so an npm mirror registry
(`--registry=https://registry.npmmirror.com`) is all a restricted network
needs.

`tingly-box` and `tb` are the same CLI; running it with no arguments shows
help. To update a global install, run `tb update` (alias `tb upgrade`): it
installs the latest npm package and restarts the running server onto it —
the same as `npm install -g tingly-box@latest` followed by `tb restart`, in
one command. The restart acts immediately — like `stop`, the command itself
is the intent — so be aware it interrupts any in-flight AI requests. If the
server was not running, `tb update` only installs; `tb start` starts the new
version. npx, Docker and standalone-binary installs are not updated by this
command; it says which update to use instead.


### Method 2: Docker
Run as a background container:
```bash
mkdir tingly-data
docker run -d \
  --name tingly-box \
  -p 12580:12580 \
  -v "$(pwd)/tingly-data:/app/.tingly-box" \
  ghcr.io/tingly-dev/tingly-box
```

For Docker Compose, building your own image, or troubleshooting, see the [Docker Guide](./docker.md).

---

## Gateway navigation

On desktop, the left rail lists the Gateway's pages, **Agent**, **Team** and **Tools**, as one block between dividers. Choose one to open its page and its own sidebar; **Agent** opens your last visible client or API configuration, not a directory. **Design** and **Projects**, the Workspace, form the next block. Up, Down, Home and End move through the rail. On a phone, opt in to the mobile interface in Preferences or with `?ui=mobile`. Tap **Gateway**, then the current page name above the content to open the page switcher. Use **More** to return to the desktop interface.

| To… | Open… |
| --- | --- |
| Configure a client | **Claude Code** for its default configuration and profiles, or **Agents** for other clients such as Codex. |
| Share access | **Team → Team Keys** for all teams, or a team's page for its rules and keys. |
| Configure an API | **API**, including **Image API** (`/image/api`). To draw instead, open **Image** on the desktop rail or **More → Image** on a phone. |
| Connect tools | **Tools → MCP Tools** to connect a source, then select or create a profile to choose what a client can use. |
| Test a request | **Tools → Bench** (below the MCP rows) is always available and marked **Experimental**. Opening it does not send a test request. |

**Missing a page?** On desktop, open its section in the rail: **Agent** lists pinned links, then Claude Code, other clients and API, split by lines; hover over a client or API row to pin or unpin it. On a phone, expand its group in the page switcher; it remembers which groups you opened, even if you closed them all.

- Use the **eye** in the sidebar or switcher header to restore hidden rows in place. Changes to visibility persist; opening groups while editing does not change your usual layout.
- **Team is built into AI Gateway and always available.** No global switch is required. Collapsing the group does not affect access. Disable a specific team on its page to suspend its keys. To delete a non-default team, move or delete its keys first.
- To enable optional features, use **Preferences → Power-ups** (on a phone, open preferences from **More**). It controls [Guardrails](./guardrails.md), Skills, VModel and Projects. Image is always available, independently of Image API visibility.

### Logs

Open **Dashboard → Overview → Logs** (`/dashboard/logs`) for model requests and HTTP requests. The gear shortcut, native menus and tray open the same page. On a phone, choose **More → Dashboard**, then **Logs** in the page switcher. Replace old `/system/logs` bookmarks; there is no redirect.

## 2. Authentication Strategy
Tingly Box uses two distinct JWT-based tokens. You can view yours by running `tingly-box token`.

| Token Type | Prefix | Target | Use Case |
| :--- | :--- | :--- | :--- |
| **User Token** | `tingly-user-` | Management API / UI | Accessing the dashboard and changing config. |
| **Model Token** | `sk-tingly-` | /openai and /anthropic | The API key you put into your Python/Node apps. |

---

## 3. Provider Management

Tingly Box supports two types of provider authentication:

| Type | How to Add | Description |
|:---|:---|:---|
| **API Key** | Web UI or CLI | Uses API tokens for authentication. Simple, works everywhere. |
| **OAuth** | Web UI only | Uses OAuth 2.0 flow for authentication. Works when API keys are unavailable. |

### Adding API Key Providers

#### Using CLI

```bash
# OpenAI example
tingly-box provider add my-openai https://api.openai.com/v1 sk-your-key openai

# Anthropic example
tingly-box provider add my-anthropic https://api.anthropic.com sk-your-key anthropic
```

#### Using Web UI

1. **Open the Web UI** at **http://localhost:12580**
2. Open **Credential → Connect AI** (on a phone, **More → Credential**) and select an API key provider.
3. **Fill in the provider details**:
   - Name: A unique identifier for this provider
   - API Base: The provider's API endpoint URL
   - API Style: Choose `openai` or `anthropic` based on the provider
   - Token: Your API key
4. **Click "Add"** to save the provider

### Adding OAuth Providers

OAuth providers can only be added through the Web UI, as they require an interactive authorization flow.

#### Available OAuth Providers

| Provider | Status | Description |
|:---|:---:|:---|
| **Claude Code** | ✅ Available | Anthropic Claude Code with full API access |
| **Gemini CLI** | 🔜 Coming Soon | Google Gemini models |
| **Qwen Code** | 🔜 Coming Soon | Alibaba Qwen models |


#### Adding an OAuth Provider

1. **Open the Web UI** at **http://localhost:12580**

2. Open **Credential → Connect AI** (on a phone, **More → Credential**).

3. **Select a provider** from the dialog (e.g., "Claude Code")

4. **Click "Authorize"** — a new browser window will open, redirecting you to the provider's OAuth authorization page (e.g., `https://claude.ai/oauth/authorize`)

5. **Complete the authorization flow** on the provider's site:
   - Log in to your account
   - Grant the requested permissions (e.g., `org:create_api_key`, `user:profile`, `user:inference`, `user:sessions:claude_code`)
   - Confirm authorization

6. **Automatic redirect** — after authorization, the provider redirects back to Tingly Box at `http://localhost:12580/callback`

7. **Provider created** — Tingly Box automatically:
   - Exchanges the authorization code for an access token
   - Creates a new provider with auto-generated name (e.g., `claude_code-a1b2c3`)
   - Stores the OAuth credentials securely
   - Displays a success confirmation

#### Managing OAuth Providers

Once added, OAuth providers appear in your provider list with special indicators:

- **Auth Type**: Displayed as "OAuth" instead of "API Key"
- **Token Management**: Access token, refresh token, and expiry time are stored
- **Auto-Refresh**: When the access token expires, Tingly Box automatically uses the refresh token to get a new one

OAuth providers work exactly like regular API key providers—you can use them in load balancing rules, call them via the unified endpoints, view token usage statistics, and delete them when no longer needed.

#### Security Notes

- The OAuth flow uses **PKCE** (Proof Key for Code Exchange) for enhanced security
- State parameters prevent CSRF attacks during the authorization flow
- Refresh tokens are stored separately and never exposed in API responses

### Supported API Styles

Tingly Box handles the translation between formats. If you add an Anthropic provider, you can still call it using the OpenAI SDK.

| Style | Description |
|:---|:---|
| **openai** | Standard JSON structure used by OpenAI, DeepSeek, Groq, etc. |
| **anthropic** | Specific message structure used by Claude models. |

---

## 4. Load Balancing & Rules
This is the core logic of Tingly Box. It maps a "virtual" model name to one or more "physical" providers.

```mermaid
flowchart TD
    A[Incoming Request<br/>model: 'gpt-3.5-turbo'] --> B{Matching Rule}
    
    subgraph Services ["Available Services for Rule"]
        C1["Service 1: openai-primary<br/>(Weight: 3)"]
        C2["Service 2: openai-backup<br/>(Weight: 1)"]
        C3["Service 3: custom-provider<br/>(Weight: 1)"]
    end

    B --> C1
    B --> C2
    B --> C3

    C1 --> D[Tactic: Weighted Round Robin]
    C2 --> D
    C3 --> D

    D --> E([Selected Provider & Model])
```
### The Architecture
1. **Rule**: Matches an incoming `model` name (e.g., `gpt-4`).
2. **Service**: A list of actual providers attached to that rule.
3. **Tactic**: The logic used to choose between them.

### Tactic Types
| Tactic | Description |
| :--- | :--- |
| **Random** | Selects a provider based on assigned `weight`. |
| **Round Robin** | Cycles through providers every $N$ requests. |
| **Token-Based** | Distributes based on historical token usage (coming soon). |

---

## 5. Integration Examples

### OpenAI SDK (Python)
```python
from openai import OpenAI

client = OpenAI(
    api_key="sk-tingly-model-xxxx", # Your Model Token
    base_url="http://localhost:12580/openai/v1"
)

response = client.chat.completions.create(
    model="gpt-3.5-turbo",
    messages=[{"role": "user", "content": "Hello Tingly!"}]
)
```

### Claude Code Integration
To use Tingly Box with the Claude CLI tool, edit your `~/.claude/settings.json`:
```json
{
  "env": {
    "ANTHROPIC_AUTH_TOKEN": "sk-tingly-model-xxxx",
    "ANTHROPIC_BASE_URL": "http://localhost:12580/anthropic/v1",
    "ANTHROPIC_MODEL": "claude-3-5-sonnet-latest"
  }
}
```

## 6. Advanced Configuration

### Error Log Filtering
Configure `~/.tingly-box/global.json` to reduce log noise.
```json
{
  "error_log_filter_expression": "StatusCode >= 400 && Method != 'GET'"
}
```

### Files & Locations
* **Config**: `~/.tingly-box/config.json` (Provider data)
* **Stats**: `~/.tingly-box/state/stats.db` (SQLite DB of token usage)
* **Logs**: `~/.tingly-box/logs/bad_requests.log`

---

## 7. Troubleshooting

* **Server won't start?** Ensure port `12580` isn't taken. Use `tingly-box start --port 9000` to change it.
* **No models showing?** Check if your provider token is valid by testing it with a direct `curl` to the vendor.
* **401 Unauthorized?** You are likely using the **User Token** where the **Model Token** is required, or vice-versa.