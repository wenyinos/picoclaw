---
id: docker
title: Docker Deployment
---

# Docker Deployment

Run PicoClaw with Docker Compose without installing anything locally.

## Docker Compose Setup

The Compose file builds local images from this repository
(`picoclaw-local:agent`, `picoclaw-local:gateway` and
`picoclaw-local:launcher`). It does not pull an upstream `docker.io/sipeed/picoclaw`
image; build and rebuild them locally with `docker compose ... build` or
`up --build`.

```bash
# 1. Clone the repo
git clone https://github.com/wenyinos/picoclaw.git
cd picoclaw

# 2. Create the data dir owned by the non-root runtime UID (default 1000:1000)
mkdir -p docker/data
sudo chown -R 1000:1000 docker/data

# 3. First run — auto-generates docker/data/config.json then exits
docker compose -f docker/docker-compose.yml --profile gateway up --build
# The container prints "First-run setup complete." and stops.

# 4. Set your API keys
vim docker/data/config.json   # Set provider API keys, bot tokens, etc.

# 5. Start
docker compose -f docker/docker-compose.yml --profile gateway up -d
```

:::tip Docker Network
By default, the Gateway listens on `127.0.0.1`. Set `PICOCLAW_GATEWAY_HOST=0.0.0.0` in your environment or config.json to expose it to the Docker host network.
:::

:::note Gateway Profile
The `gateway` profile only serves the webhook handlers (including Pico when enabled) and health endpoints on the gateway port. It does not expose generic REST chat endpoints. The Launcher mode adds the browser UI on port 18800.
:::

:::info Restart Policy
The gateway and launcher services use `restart: unless-stopped` so they automatically restart after crashes or system reboots, unless explicitly stopped.
:::

## Launcher Mode (Web Console)

The Launcher provides a browser-based setup UI on port **18800**:

```bash
docker compose -f docker/docker-compose.yml --profile launcher up -d --build
```

Open `http://localhost:18800` to manage models, channels, and the gateway process.
The host ports bind to `127.0.0.1` by default; `PICOCLAW_LAUNCHER_BIND` can change
the host bind address (the container listens on `0.0.0.0` internally).

:::warning Dashboard password

On first launch, open `/launcher-setup` and paste the one-time setup token: inside
the container it is written to `$PICOCLAW_HOME/launcher-setup-token`
(`docker/data/launcher-setup-token` in the bind mount, mode 0600), or provide it
with the `PICOCLAW_LAUNCHER_SETUP_TOKEN` environment variable. API clients send
`X-PicoClaw-Setup-Token` (or `bootstrap_token`). The token is removed after the
password is created. The console no longer supports `PICOCLAW_LAUNCHER_TOKEN` or
`?token=` login. Keep the default loopback binding; do not expose the launcher to
untrusted networks or the public internet without TLS and your own access layer
(reverse proxy, VPN, etc.).
:::

## Agent Mode

```bash
# One-shot question
docker compose -f docker/docker-compose.yml run --rm picoclaw-agent -m "What is 2+2?"

# Interactive mode
docker compose -f docker/docker-compose.yml run --rm picoclaw-agent
```

## Build metadata and verification

Set `PICOCLAW_VERSION`, `PICOCLAW_GIT_COMMIT` and `PICOCLAW_BUILD_TIME` before
building; Compose passes them as the `VERSION`, `GIT_COMMIT` and `BUILD_TIME`
build arguments to both Dockerfiles. After deployment, verify the image matches
the intended build:

```bash
docker compose -f docker/docker-compose.yml exec picoclaw-gateway picoclaw version
# Launcher: check the version shown in the dashboard (backed by /api/system/version),
# or inspect the binary inside the image:
docker compose -f docker/docker-compose.yml run --rm --entrypoint picoclaw picoclaw-launcher version
```

The launcher image embeds the same build metadata and prefers the gateway
binary's `picoclaw version` output for its version display.

## Update

Rebuild local images whenever the source changes; there is no `docker compose pull`
step for this fork's local image chain.

```bash
docker compose -f docker/docker-compose.yml build
docker compose -f docker/docker-compose.yml --profile gateway up -d
```

## Non-root runtime

Compose runs every service as a non-root UID/GID via
`user: "${PICOCLAW_UID:-1000}:${PICOCLAW_GID:-1000}"` (default `1000:1000`).
Images are still built and `onboard`ed as root, but the runtime `HOME` is
`/home/picoclaw` and `PICOCLAW_HOME` is `/home/picoclaw/.picoclaw`; the
`./data` bind mount is mounted at `/home/picoclaw/.picoclaw`.

When upgrading from the old `/root/.picoclaw` mount, or on a fresh checkout
before the first run (Docker creates missing bind directories as root), make
the data directory writable by the runtime UID (or export your own
`PICOCLAW_UID`/`PICOCLAW_GID`):

```bash
mkdir -p docker/data
sudo chown -R 1000:1000 docker/data
```

For `docker-compose.full.yml`, `../config/config.json` is mounted read-only at
`/home/picoclaw/.picoclaw/config.json` and must be readable by that UID; the
`picoclaw-workspace` and `picoclaw-npm-cache` named volumes must also be owned
by it (`NPM_CONFIG_CACHE=/home/picoclaw/.npm` is set in Compose). Recreate or
`chown` those volumes after upgrading from root-based containers.

## Quick Start

### 1. Initialize

```bash
picoclaw onboard
```

### 2. Configure `~/.picoclaw/config.json`

#### Model List

Add one or more model providers:

```json
{
  "model_list": [
    {
      "model_name": "ark-code-latest",
      "model": "volcengine/ark-code-latest",
      "api_keys": [
        "sk-your-volcengine-key"
      ]
    },
    {
      "model_name": "gpt-5.4",
      "model": "openai/gpt-5.4",
      "api_keys": [
        "your-openai-key"
      ]
    },
    {
      "model_name": "claude-sonnet-4.6",
      "model": "anthropic/claude-sonnet-4-6",
      "api_keys": [
        "your-anthropic-key"
      ]
    }
  ],
  "agents": {
    "defaults": {
      "model_name": "gpt-5.4"
    }
  }
}
```

#### Web Tools (Optional)

Configure a web search provider for the agent's search tool:

```json
{
  "tools": {
    "web": {
      "tavily": {
        "enabled": false,
        "api_keys": ["YOUR_TAVILY_API_KEY"],
        "max_results": 5
      },
      "deepseek_search": {
        "enabled": false,
        "api_key": "YOUR_DEEPSEEK_API_KEY",
        "max_results": 10
      },
      "serpapi": {
        "enabled": false,
        "api_key": "YOUR_SERPAPI_KEY",
        "max_results": 10
      }
    }
  }
}
```

**Get API Keys:**

| Service | Link |
| --- | --- |
| Tavily | [tavily.com](https://tavily.com) (1000 free queries/month) |
| DeepSeek Search | [api-docs.deepseek.com](https://api-docs.deepseek.com/zh-cn/guides/search/) |
| SerpAPI | [serpapi.com](https://serpapi.com/) |

### 3. Start Chatting

```bash
picoclaw agent -m "Summarize the latest Rust release notes"
```
