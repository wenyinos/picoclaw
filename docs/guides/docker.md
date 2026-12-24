# 🐳 Docker & Quick Start Guide

> Back to [README](../README.md)

## 🐳 Docker Compose

You can also run PicoClaw using Docker Compose without installing anything locally.

```bash
# 1. Clone this repo
git clone https://github.com/wenyinos/picoclaw.git
cd picoclaw

# 2. Create the data dir owned by the non-root runtime UID (default 1000:1000)
mkdir -p docker/data
sudo chown -R 1000:1000 docker/data

# 3. First run — auto-generates docker/data/config.json then exits
#    (only triggers when both config.json and workspace/ are missing)
docker compose -f docker/docker-compose.yml --profile gateway up --build
# The container prints "First-run setup complete." and stops.

# 4. Set your API keys
vim docker/data/config.json   # Set provider API keys, bot tokens, etc.

# 5. Start
docker compose -f docker/docker-compose.yml --profile gateway up -d
```

> [!TIP]
> **Docker Users**: By default, the Gateway listens on `127.0.0.1` which is not accessible from the host. If you need to access the health endpoints or expose ports, set `PICOCLAW_GATEWAY_HOST=0.0.0.0` in your environment or update `config.json`.

> [!NOTE]
> The `gateway` profile only serves the webhook handlers (including Pico when enabled) and health endpoints on the gateway port, so it does not expose generic REST chat endpoints such as `/chat` or `/a2a`. Launcher mode adds the browser UI plus `/api/pico/info` and an authenticated `/pico/ws` proxy on the launcher port, but `/pico/ws` is also available directly on the gateway whenever the Pico channel is enabled.

```bash
# 5. Check logs
docker compose -f docker/docker-compose.yml logs -f picoclaw-gateway

# 6. Stop
docker compose -f docker/docker-compose.yml --profile gateway down
```

The Compose file builds local images from this repository (`picoclaw-local:agent`, `picoclaw-local:gateway`, `picoclaw-local:launcher`) instead of pulling a mutable upstream tag. Optionally pass build metadata with `PICOCLAW_VERSION`, `PICOCLAW_GIT_COMMIT` and `PICOCLAW_BUILD_TIME`; they are injected into the image labels and binary version output.

### Launcher Mode (Web Console)

The `launcher` image includes both binaries (`picoclaw`, `picoclaw-launcher`) and starts the web console by default, which provides a browser-based UI for configuration and chat.

```bash
docker compose -f docker/docker-compose.yml --profile launcher up -d
```

Open http://localhost:18800 in your browser. The launcher manages the gateway process automatically. Published ports bind to `127.0.0.1` by default; set `PICOCLAW_LAUNCHER_BIND` only when you intentionally expose the console. The first-run dashboard setup token is available via `PICOCLAW_LAUNCHER_SETUP_TOKEN` or the `launcher-setup-token` file under the mounted PicoClaw home.

> [!WARNING]
> The web console is protected by dashboard password login. **Do not** expose the launcher to untrusted networks or the public internet. See [Web launcher dashboard](configuration.md#web-launcher-dashboard) in the Configuration Guide.

### Agent Mode (One-shot)

```bash
# Ask a question
docker compose -f docker/docker-compose.yml run --rm picoclaw-agent -m "What is 2+2?"

# Interactive mode
docker compose -f docker/docker-compose.yml run --rm picoclaw-agent
```

### Update

```bash
docker compose -f docker/docker-compose.yml build
docker compose -f docker/docker-compose.yml --profile gateway up -d
```

### Non-root runtime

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

### 🚀 Quick Start

> [!TIP]
> Set your API Key in `~/.picoclaw/config.json`. Get API Keys: [Volcengine (CodingPlan)](https://www.volcengine.com/activity/codingplan?utm_campaign=PicoClaw&utm_content=PicoClaw&utm_medium=devrel&utm_source=OWO&utm_term=PicoClaw) (LLM) · [OpenRouter](https://openrouter.ai/keys) (LLM) · [Zhipu](https://open.bigmodel.cn/usercenter/proj-mgmt/apikeys) (LLM). Web search is optional — get a free [Tavily API](https://tavily.com) (1000 free queries/month) or use DeepSeek Search.

**1. Initialize**

```bash
picoclaw onboard
```

**2. Configure** (`~/.picoclaw/config.json`)

```json
{
  "agents": {
    "defaults": {
      "workspace": "~/.picoclaw/workspace",
      "model_name": "gpt-5.4",
      "max_tokens": 8192,
      "temperature": 0.7,
      "max_tool_iterations": 20
    }
  },
  "model_list": [
    {
      "model_name": "ark-code-latest",
      "provider": "volcengine",
      "model": "ark-code-latest",
      "api_keys": ["sk-your-api-key"],
      "api_base":"https://ark.cn-beijing.volces.com/api/coding/v3"
    },
    {
      "model_name": "gpt-5.4",
      "provider": "openai",
      "model": "gpt-5.4",
      "api_keys": ["your-api-key"],
      "request_timeout": 300
    },
    {
      "model_name": "claude-sonnet-4.6",
      "provider": "anthropic",
      "model": "claude-sonnet-4.6",
      "api_keys": ["your-anthropic-key"]
    }
  ],
  "tools": {
    "web": {
      "enabled": true,
      "fetch_limit_bytes": 10485760,
      "format": "plaintext",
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

> **New**: The `model_list` configuration format allows zero-code provider addition. See [Model Configuration](#model-configuration-model_list) for details.
> `request_timeout` is optional and uses seconds. If omitted or set to `<= 0`, PicoClaw uses the default timeout (120s).

**3. Get API Keys**

* **LLM Provider**: [OpenRouter](https://openrouter.ai/keys) · [Zhipu](https://open.bigmodel.cn/usercenter/proj-mgmt/apikeys) · [Anthropic](https://console.anthropic.com) · [OpenAI](https://platform.openai.com) · [Gemini](https://aistudio.google.com/api-keys)
* **Web Search** (optional):
  * [Tavily](https://tavily.com) - Optimized for AI Agents (1000 requests/month)
  * SerpAPI - Google web and image search (API key required)
  * [DeepSeek Search](https://api-docs.deepseek.com/zh-cn/guides/search/) - Paid per successful request

> **Note**: See `config.example.json` for a complete configuration template.

**4. Chat**

```bash
picoclaw agent -m "What is 2+2?"
```

That's it! You have a working AI assistant in 2 minutes.

---
