![Tingly Box Web UI Demo](./docs/hero.png)

<h1 align="center">Tingly Box</h1>

<p align="center">
  <a href="#quick-start">Quick Start</a> •
  <a href="#key-features">Features</a> •
  <a href="#integration-guide">Integration</a> •
  <a href="#documentation">Documentation</a> •
  <a href="https://github.com/tingly-dev/tingly-box/issues">Issues</a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&logo=go" alt="Go Version" />
  <img src="https://img.shields.io/badge/License-MPL%202.0-brightgreen.svg" alt="License" />
  <img src="https://img.shields.io/badge/Platform-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey" alt="Platform" />
</p>

Tingly Box **connects any agent to any model** — for you and your whole team, with built-in power-ups.

## Key Features

* **Any Agent ⇄ Any Model**
  * Unified endpoint for AI — bridge any providers, with protocols translated both ways
  * One-click config for Agents — Claude Code, OpenCode, Codex, Xcode, and more
  * Profiles for Claude Code — switch models for different scenarios
  * Both API keys and OAuth — use your existing quotas anywhere
  * Smart Routing — route across models and tokens by cost, speed, or custom policies
* **Team AI Management**
  * Shared team endpoint with centrally managed model rules
  * Dedicated keys per member, with data isolated per user
  * Per-member usage tracking
* **Cache First**
  * One of the best protocol implementation, support translate cross each others
  * Care about the cache, efficient and cost-effective
  * Edge-cloud relay for sustained performance.
* **[Gateway and workspace features](./docs/user-manual.md#gateway-navigation)**
  * MCP tools and profiles, built-in Bench (Experimental), optional Guardrails and Skills, and Dashboard usage analytics
  * Image API — image generation and editing through the same gateway, with a built-in playground
  * Remote Control — drive agents via Telegram, Weixin, WeCom, Feishu, Lark, and DingTalk
* **Production-Ready**
  * VModel (Virtual Model) — for testing, validation, and benchmarking
  * Harness-driven for robustness across protocols, routing, and clients
  * UX-first visual management of providers, models, team, and remote bots
  * Blazing fast — typically adds **< 1ms** of overhead

## Preview

![Tingly Box Web UI Demo](./docs/images/output.gif)

## Quick Start

[English](https://github.com/tingly-dev/tingly-box/issues/678#issuecomment-4273812882) | [中文](https://github.com/tingly-dev/tingly-box/issues/678#issue-4244345496) | [Fault Record](https://github.com/tingly-dev/tingly-box/discussions/626)

### Install

<details open>
<summary><strong>Install globally with npm (recommended)</strong></summary>

```bash
npm install -g tingly-box@latest   # --registry=<mirror> works here too

tb start   # tb = tingly-box; runs in the background (--no-daemon for foreground)
tb open    # open the web UI

# update: reinstall, then restart to apply
npm install -g tingly-box@latest
tb restart
```

> if any trouble, please check tingly-box output, or call for an issue to help.

</details>

<details>
<summary><strong>Run with npx</strong></summary>

```bash
# One command: fetch, restart the server in the background, migrate and open the web UI
# (a golang binary release; npx wraps the cli for convenience)
npx tingly-box@latest

# or -y for convenience
npx -y tingly-box@latest

# the binary for your platform comes from npm too (no GitHub download),
# so an npm mirror is all you need for CN (one of below)
npx --registry=https://registry.npmmirror.com -y tingly-box@latest
npx --registry=https://mirrors.huaweicloud.com/repository/npm/ -y tingly-box@latest
npx --registry=http://mirrors.tencent.com/npm/ -y tingly-box@latest
```

</details>

<details>
<summary><strong>Install Node & NPX</strong></summary>

```
# MacOS & Linux
## Install Node.js LTS via nvm
curl -o- https://raw.githubusercontent.com/nvm-sh/nvm/master/install.sh | bash

## Restart terminal or load nvm
source ~/.nvm/nvm.sh

## Install Node.js LTS
nvm install --lts

## Verify installation
node -v
npx -v
```

```
# Windows
## Powershell with Winget
winget install OpenJS.NodeJS.LTS

## Restart terminal, then verify installation
node -v
npx -v

## Or download and install Node.js LTS manually:
https://nodejs.org/en/download
```

</details>

<details open>
<summary><strong>From Docker (GitHub Host)</strong></summary>

```bash
mkdir tingly-data
docker run -d \
  --name tingly-box \
  -p 12580:12580 \
  -v `pwd`/tingly-data:/app/.tingly-box \
  ghcr.io/tingly-dev/tingly-box
```

</details>

For Docker Compose (recommended for isolated env), building your own image, or troubleshooting — see the [Docker Guide](./docs/docker.md).

### Integration Guide

<details>
<summary><strong>Agent Integration - Claude Code / Claude Desktop / OpenCode / Codex / Xcode / VSCode / OpenClaw</strong></summary>

- Claude Code (support 1-click config)
- OpenCode (support 1-click config)
- Xcode (require manual config)
- ……

Open **Gateway → Claude Code** or **Gateway → Agents** and follow the client’s setup guide. For the phone switcher and hidden entries, see [Gateway navigation](./docs/user-manual.md#gateway-navigation).

![Agent Integration Demo](./docs/images/1-2-claude-code.png)

</details>

<details>
<summary><strong>Team - Shared Model Deployment</strong></summary>

**Team is built into AI Gateway and always available. No global switch is required.** Disable an individual team or delete it when eligible without removing Team from navigation.

Give your whole team one endpoint backed by centrally managed model rules. Each member gets a dedicated Team Key, and usage is tracked per user.

1. Open Web UI like `http://localhost:12580`
2. Open **Gateway → Team**, choose a team and configure its rules. Hand out keys from **Team Keys**.
3. Track per-user consumption under **Dashboard → Team usage**

![Team Demo](./docs/images/2-1-team.png)

![Team Usage Demo](./docs/images/4-1-team-usage.png)

</details>

<details>
<summary><strong>Image API</strong></summary>

Route image generation and editing through the same gateway. Point any OpenAI-compatible image client at `http://localhost:12580/tingly/imagegen` and configure routing rules in **Gateway → API → Image API**. The drawing workspace is always available under **Image** on desktop or **More → Image** on a phone.

![Image Playground Demo](./docs/images/3-1-image-playground.png)

![Image API Demo](./docs/images/3-2-image-api.png)

</details>

<details>
<summary><strong>DeepSeek Best Compatibility</strong></summary>

DeepSeek is optimized for mainstream agent workflows, offering broad compatibility across protocol adapters, agent clients, extended context, vision, web search, and cache optimization.

| Module                           |      Status | What It Solves                                                        |
| -------------------------------- | ----------: | --------------------------------------------------------------------- |
| Model List                       | ✅ Supported | Keeps the official model list up to date in real time                 |
| Protocol Adaptation              | ✅ Supported | Supports official Anthropic/OpenAI APIs with bidirectional conversion |
| Reasoning Capability             | ✅ Supported | Provides compatibility with Thinking workflows                        |
| Cache Hit Optimization           | ✅ Supported | Improves cache hit rates for DeepSeek requests                        |
| Vision Proxy                     | ✅ Supported | Enables DeepSeek to understand and process images                     |
| Web Search                       | ✅ Supported | Calls official Web tools through the Anthropic endpoint               |
| 1M Context Window                | ✅ Supported | Enables one-click setup for 1M context                                |
| Codex Adaptation                 | ✅ Supported | Ensures compatibility with mainstream agent workflows                 |
| Claude Code / Desktop Adaptation | ✅ Supported | Ensures compatibility with mainstream agent workflows                 |

Supports one-click configuration where available. For applications that require manual setup, detailed in-app configuration guides are provided.

Any compatible application is ready to use.

> Detailed configuration guides are available inside each application.

</details>

<details>
<summary><strong>Remote Control Agent via IM Bots - TG / DingTalk / Feishu / Lark / Weixin / WeCom</strong></summary>

Tingly Box now supports remote control through popular IM platforms. Interact with your AI agents remotely without direct server access.

**Supported Platforms**

- ✅ Telegram
- ✅ DingTalk
- ✅ Feishu
- ✅ Lark
- ✅ Weixin
- ✅ WeCom

**Quick Setup**

1. Open Web UI like `http://localhost:12580`
2. Enable **Projects** in **Preferences → Power-ups**, then open **Projects → IM Bots**.
3. Configure your preferred IM platform bot
4. Start interacting with your agents remotely

**Use Cases**

- Execute tasks and queries from your phone or any device
- Team collaboration with shared agent access
- Monitor and control agents while away from your workstation

![Remote Control Demo](./docs/images/5-1-remote.png)

</details>

<details>
<summary><strong>OpenAI SDK</strong></summary>

```python
from openai import OpenAI

client = OpenAI(
    api_key="your-tingly-model-token",
    base_url="http://localhost:12580/tingly/openai/v1"
)

response = client.chat.completions.create(
    model="tingly-gpt",
    messages=[{"role": "user", "content": "Hello!"}]
)
print(response)
```

</details>

<details>
<summary><strong>Anthropic SDK</strong></summary>

```python
from anthropic import Anthropic

client = Anthropic(
    api_key="your-tingly-model-token",
    base_url="http://localhost:12580/tingly/anthropic"
)

response = client.messages.create(
    model="tingly",
    max_tokens=1024,
    messages=[
        {"role": "user", "content": "Hello!"}
    ]
)
print(response)
```

> Tingly Box proxies requests transparently for SDKs and CLI tools.

</details>

<details>
<summary><strong>Using OAuth Providers</strong></summary>

For Claude Code Enterprise, see [enterprise authentication and troubleshooting](./docs/user-manual.md#claude-code-enterprise).

You can also add OAuth providers (like Claude Code) and use your existing quota in any OpenAI-compatible tool:

```bash
# 1. Add Claude Code via OAuth in Web UI (http://localhost:12580)
# 2. Configure your tool with Tingly Box endpoint
```

Requests route through your OAuth-authorized provider, using your existing Claude Code quota instead of requiring a separate API key.

This works with any tool that supports OpenAI-compatible endpoints: Cherry Studio, VS Code extensions, or custom AI agents.

![OAuth Provider Demo](./docs/images/6-1-connect-ai.png)

</details>

<details>
<summary><strong>Self-Hosted Model Servers - vLLM / SGLang / Ollama / LM Studio / LocalAI / Jan</strong></summary>

Already running your own inference server? Tingly Box connects to it like any other provider and exposes it through the same unified gateway.

**Supported out of the box**

- vLLM
- SGLang
- Ollama
- LM Studio
- LocalAI
- Jan

Anything else that speaks an OpenAI/Anthropic-compatible API still works via **Custom endpoint**.

**Quick Setup**

1. Open Web UI like `http://localhost:12580`
2. Click **Connect AI** → pick your engine from the **Self-hosted** section (default URL and key are pre-filled)
3. **Test Connection**, then save — it's now usable like any other provider

</details>

<details>
<summary><strong>Web Management UI</strong></summary>

Launch the web management interface:

```bash
npx tingly-box@latest
```

Then open `http://localhost:12580` in your browser.

![Dashboard](./docs/images/4-2-dashboard.png)

</details>

## Documentation

**[User Manual](./docs/user-manual.md)** – Installation, configuration, and operational guide

**[Docker Guide](./docs/docker.md)** – Building, running, and troubleshooting the Docker images

**[Guardrails](./docs/guardrails.md)** – Policy-based safety checks, built-in protections, and protected credential masking

**[MCP tools and profiles](./docs/mcp-testing.md)** – Gateway navigation and verification

## Contributing

By contributing to this repository, you agree that your contributions may be
included in this project under the MPL-2.0 and may also be used by Tingly Inc.
under separate commercial licensing terms.

See CONTRIBUTING.md and NOTICE for details.

---

We welcome contributions! Check the steps below to build from source code.

<details>
<summary><strong>Contributing Guide — Build &amp; Dev</strong></summary>

### Prerequisites

| Tool    | Version | Install                                                                                       |
| ------- | ------- | --------------------------------------------------------------------------------------------- |
| Go      | 1.26+   | https://go.dev/doc/install                                                                    |
| Node.js | 20+     | https://nodejs.org/                                                                           |
| pnpm    | latest  | `npm install -g pnpm`                                                                         |
| task    | latest  | `go install github.com/go-task/task/v3/cmd/task@latest` or https://taskfile.dev/installation/ |

> Tip: you can also copy individual shell commands out of `Taskfile.yml` and run them directly if you prefer not to install `task`.

### 1. Clone and init submodules

```bash
git clone https://github.com/tingly-dev/tingly-box.git
cd tingly-box
git submodule update --init --recursive
```

### 2. Frontend development

The frontend is a React + Vite app located in `frontend/`. You can work on it independently of the Go backend.

> **Login token:** the frontend requires an auth token to log in. When the backend starts it prints the full login URL (e.g. `Web UI: http://localhost:12580/login/<token>`). If you need to retrieve it later, run:
> ```bash
> tingly-box token view auth --reveal
> ```

**Mock mode** – no running backend required, uses built-in fixture data:

```bash
task web:mock
# or directly:
cd frontend && pnpm install && pnpm dev:mock
```

Open http://localhost:9245 in your browser. Use the token obtained above to log in.

**Dev mode** – proxies API calls to a local backend (start the backend first, see step 3):

```bash
task web
# or directly:
cd frontend && pnpm install && pnpm dev
```

### 3. Backend development

Run the Go server (hot-reload via `go run`):

```bash
task start
# or directly:
go run ./cli/tingly-box --verbose start --debug --port 12580 --browser=false
```

Open http://localhost:12580 in your browser (serves the last built frontend bundle).

### 4. Full build (frontend + backend binary)

Builds the frontend, embeds it into the binary, then compiles Go:

```bash
task build
```

The output binary is written to `./build/tingly-box`. A rerun skips what didn't change: `pnpm install` (until `package.json` or the lockfile changes), the frontend bundle (until `frontend/` changes; `task web:bundle --force` rebuilds it) and the link (until the Go code, the bundle or the commit changes). A local build reports its commit's time as Build Time, and `-dirty` after the commit when the tree has uncommitted changes. `task go:build` rebuilds just the binary with the UI already in `internal/web/dist`.

### 5. GUI binary (Wails) *(optional)*

> The GUI build is not yet publicly released. Skip this step unless you are specifically working on the desktop app.

```bash
task wails:build
```

### Other useful commands

```bash
task swagger        # Regenerate openapi.json from Go source
task codegen        # Regenerate frontend API client from openapi.json
task go:test        # Run Go unit tests
```

</details>

## Sponsors

If Tingly Box has been useful to you, consider supporting its development.

**Donations are optional.** A ⭐ on GitHub or a contribution is just as appreciated.

<div align="left">

|   Sponsor   |                Details                |
| :---------: | :-----------------------------------: |
| 0xbeekeeper |             First Sponsor             |
|  richardxx  | Long Term Claude Subscription Support |
| huajiankan  |      Figma Subscription Support       |

</div>

<div align="left">

| Github Sponsors                                             |                                                            WeChat                                                             |                                                          Alipay                                                           |
| :---------------------------------------------------------- | :---------------------------------------------------------------------------------------------------------------------------: | :-----------------------------------------------------------------------------------------------------------------------: |
| ❤️ [Github Sponsors](https://github.com/sponsors/tingly-dev) | <img src="https://github.com/tingly-dev/tingly-box/blob/main/docs/donation/wechat.jpg?raw=true" width="100" alt="WeChat Pay"> | <img src="https://github.com/tingly-dev/tingly-box/blob/main/docs/donation/alipay.jpg?raw=true" width="100" alt="Alipay"> |

</div>

## Contributors

<br />

<table border="0" cellpadding="0" cellspacing="0" style="border:none; border-collapse:collapse; ">
  <tr style="border:none;">
    <td style="border:none; padding:4px;">
      <img width="140" height="140" alt="image" src="https://github.com/user-attachments/assets/ee8bfa35-3c19-4ddb-8e2d-cb0416f3f7b7" style="display:block; border:none;" />
    </td>
    <td style="border:none; padding:4px;">
      <img width="144" height="144" alt="image" src="https://github.com/user-attachments/assets/91d2fed3-158a-4dd9-9f8c-9ac552d4dc22" style="display:block; border:none;" />
    </td>
    <td style="border:none; padding:4px;">
      <img width="140" height="140" alt="image" src="https://github.com/user-attachments/assets/9e485b5c-dc2d-4d4e-be69-f8559bbb830c" style="display:block; border:none;" />
    </td>
    <td style="border:none; padding:4px;">
      <img width="133" height="133" alt="image" src="https://github.com/user-attachments/assets/8450f42c-61e4-4cce-8025-95956146fc35" style="display:block; border:none;" />
    </td>
    <td style="border:none; padding:4px;">
      <img width="140" height="140" alt="image" src="https://github.com/user-attachments/assets/1b216610-6fe3-4567-8066-dbc5249b2cbc" style="display:block; border:none;" />
    </td>
  </tr>
</table>

[![Contributors](https://contrib.rocks/image?repo=tingly-dev/tingly-box)](https://github.com/tingly-dev/tingly-box/graphs/contributors)

## Tech Support

|                                                              Telegram                                                              |                                                               Wechat                                                               |
| :--------------------------------------------------------------------------------------------------------------------------------: | :--------------------------------------------------------------------------------------------------------------------------------: |
| <img width="100" height="100" alt="image" src="https://github.com/user-attachments/assets/56022b70-97da-498f-bf83-822a11668fa7" /> | <img width="100" height="100" alt="image" src="https://github.com/user-attachments/assets/30d24cc5-666c-425a-b8d2-5f353af453de" /> |
|                                                   https://t.me/+V1sqeajw1pYwMzU1                                                   |                                                             tingly-box                                                             |

## License

This project is available under:
- **MPL-2.0 · © Tingly Dev** – See [LICENSE.txt](./LICENSE.txt)
- **Commercial License · © Tingly Dev** – See [LICENSE-COMMERCIAL.txt](./LICENSE-COMMERCIAL.txt)

For commercial licensing inquiries, contact [box@tingly.dev](mailto:box@tingly.dev).

