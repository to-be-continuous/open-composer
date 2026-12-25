# open-composer

Unified A2A web orchestrator for multiple coding agent SDKs (**Antigravity**, **Mistral**, **Pi**) built on Go, the **Ergo** actor framework, the official **A2A** Go SDK, and an **MCP** client bridge to an external Proxmox MCP server.

## Architecture

- **Frontend (`internal/webui`)**: server-rendered **HTML + CSS only** (0 bytes of JavaScript, enforced by strict `Content-Security-Policy` and automated tests) with a hard **48 KB max page budget** (combined HTML + CSS).
- **Actor runtime (`internal/actor`)**: Ergo Framework (`ergo.services/ergo`) OTP supervision tree (`OneForOne`, `Transient` restart) managing three supervised actors:
  - `agent_registry`: owns the **Antigravity**, **Mistral**, and **Pi** SDK adapters and routes unified A2A invocations.
  - `task_store`: actor-confined bounded task history (zero mutexes).
  - `proxmox_mcp`: supervises the MCP client session to the external Proxmox MCP server.
- **Unified A2A Gateway (`internal/a2agw`)**: built on `github.com/a2aproject/a2a-go/v2`:
  - `GET /.well-known/agent-card.json` — unified Open-Composer `AgentCard`.
  - `GET /agents/{id}/.well-known/agent-card.json` — per-agent `AgentCard` (`antigravity`, `mistral`, `pi`).
  - `POST /a2a` — standard A2A JSON-RPC 2.0 endpoint.
- **External Proxmox MCP Bridge (`internal/proxmoxmcp`)**: built on `github.com/modelcontextprotocol/go-sdk/mcp` using Streamable HTTP transport to connect to your separate Proxmox MCP server repository.

## Running Locally

```bash
nix develop --command go run ./cmd/open-composer \
  -addr 127.0.0.1:8080 \
  -base-url http://127.0.0.1:8080
```

### Configuration (Environment Variables / Flags)

| Env var | Flag | Default | Purpose |
|---|---|---|---|
| `OPEN_COMPOSER_ADDR` | `-addr` | `127.0.0.1:8080` | HTTP listen address |
| `OPEN_COMPOSER_BASE_URL` | `-base-url` | `http://127.0.0.1:8080` | Public base URL for A2A AgentCards |
| `OPEN_COMPOSER_NODE_NAME` | `-node-name` | `open-composer@localhost` | Ergo actor node name |
| `OPEN_COMPOSER_PROXMOX_MCP_URL` | `-proxmox-mcp-url` | *(empty)* | External Proxmox MCP Streamable HTTP endpoint |
| `OPEN_COMPOSER_ANTIGRAVITY_A2A_URL` | `-antigravity-a2a-url` | *(empty)* | Remote Antigravity A2A JSON-RPC endpoint |
| `OPEN_COMPOSER_MISTRAL_A2A_URL` | `-mistral-a2a-url` | *(empty)* | Remote Mistral A2A JSON-RPC endpoint |
| `OPEN_COMPOSER_PI_A2A_URL` | `-pi-a2a-url` | *(empty)* | Remote Pi A2A JSON-RPC endpoint |

## Quality Gates

```bash
nix flake check
nix develop --command ./scripts/verify-golang.sh --all
nix build
```
