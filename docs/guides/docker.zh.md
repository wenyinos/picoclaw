# 🐳 Docker 与快速开始

> 返回 [README](../project/README.zh.md)

## 🐳 Docker Compose

您也可以使用 Docker Compose 运行 PicoClaw，无需在本地安装任何环境。

```bash
# 1. 克隆仓库
git clone https://github.com/wenyinos/picoclaw.git
cd picoclaw

# 2. 创建非 root 运行时 UID（默认 1000:1000）可写的数据目录
mkdir -p docker/data
sudo chown -R 1000:1000 docker/data

# 3. 首次运行 — 自动生成 docker/data/config.json 后退出
#    （仅在 config.json 和 workspace/ 都不存在时触发）
docker compose -f docker/docker-compose.yml --profile gateway up --build
# 容器打印 "First-run setup complete." 后自动停止

# 4. 填写 API Key 等配置
vim docker/data/config.json   # 设置 provider API key、Bot Token 等

# 5. 正式启动
docker compose -f docker/docker-compose.yml --profile gateway up -d
```

> [!TIP]
> **Docker 用户**: 默认情况下, Gateway 监听 `127.0.0.1`，该端口不会暴露到容器外。如果需要通过端口映射访问健康检查接口，请在环境变量中设置 `PICOCLAW_GATEWAY_HOST=0.0.0.0` 或修改 `config.json`。

```bash
# 5. 查看日志
docker compose -f docker/docker-compose.yml logs -f picoclaw-gateway

# 6. 停止
docker compose -f docker/docker-compose.yml --profile gateway down
```

Compose 使用本仓库源码构建本地镜像（`picoclaw-local:agent`、`picoclaw-local:gateway`、`picoclaw-local:launcher`），不再拉取可变的上游标签。可选通过 `PICOCLAW_VERSION`、`PICOCLAW_GIT_COMMIT`、`PICOCLAW_BUILD_TIME` 传入构建标识，用于镜像标签与二进制版本输出。

### Launcher 模式 (Web 控制台)

`launcher` 镜像包含两个二进制文件（`picoclaw`、`picoclaw-launcher`），默认启动 Web 控制台，提供基于浏览器的配置和聊天界面。

```bash
docker compose -f docker/docker-compose.yml --profile launcher up -d
```

在浏览器中打开 <http://localhost:18800>。Launcher 会自动管理 Gateway 进程。映射到宿主机的端口默认绑定 `127.0.0.1`；只有明确要暴露控制台时才修改 `PICOCLAW_LAUNCHER_BIND`。首次设置 dashboard 密码的一次性令牌可通过 `PICOCLAW_LAUNCHER_SETUP_TOKEN` 提供，或读取挂载的 PicoClaw home 目录下的 `launcher-setup-token` 文件。

> [!WARNING]
> Web 控制台通过 dashboard 登录密码保护。**不要**将启动器暴露到不可信网络或公网。完整说明见 [配置指南](configuration.md) 中的「Web 启动器控制台」一节。

### Agent 模式 (一次性运行)

```bash
# 提问
docker compose -f docker/docker-compose.yml run --rm picoclaw-agent -m "2+2 等于几？"

# 交互模式
docker compose -f docker/docker-compose.yml run --rm picoclaw-agent
```

### 更新镜像

```bash
docker compose -f docker/docker-compose.yml build
docker compose -f docker/docker-compose.yml --profile gateway up -d
```

### 非 root 运行

Compose 通过 `user: "${PICOCLAW_UID:-1000}:${PICOCLAW_GID:-1000}"`（默认
`1000:1000`）以非 root UID/GID 运行所有服务。镜像仍在构建期以 root 执行并完成
`onboard`，但运行时 `HOME=/home/picoclaw`、`PICOCLAW_HOME=/home/picoclaw/.picoclaw`，
`./data` 绑定挂载到 `/home/picoclaw/.picoclaw`。

从旧的 `/root/.picoclaw` 挂载升级时，或全新检出且在首次运行前（Docker 会把缺失的
绑定目录创建为 root 所有），需让数据目录对运行时 UID 可写（或自行导出
`PICOCLAW_UID`/`PICOCLAW_GID`）：

```bash
mkdir -p docker/data
sudo chown -R 1000:1000 docker/data
```

`docker-compose.full.yml` 中 `../config/config.json` 以只读方式挂载到
`/home/picoclaw/.picoclaw/config.json`，须对该 UID 可读；`picoclaw-workspace` 与
`picoclaw-npm-cache` 命名卷也须归属该 UID（Compose 已设置
`NPM_CONFIG_CACHE=/home/picoclaw/.npm`）。从 root 容器升级后请重建或 `chown` 这些卷。

---

## 🚀 快速开始

> [!TIP]
> 在 `~/.picoclaw/config.json` 中设置您的 API Key。获取 API Key: [火山引擎 (CodingPlan)](https://www.volcengine.com/activity/codingplan?utm_campaign=PicoClaw&utm_content=PicoClaw&utm_medium=devrel&utm_source=OWO&utm_term=PicoClaw) (LLM) · [OpenRouter](https://openrouter.ai/keys) (LLM) · [Zhipu (智谱)](https://open.bigmodel.cn/usercenter/proj-mgmt/apikeys) (LLM)。网络搜索是 **可选的** — 获取免费的 [Tavily API](https://tavily.com)（每月 1000 次免费查询），或使用 DeepSeek 搜索。

**1. 初始化 (Initialize)**

```bash
picoclaw onboard
```

**2. 配置 (Configure)** (`~/.picoclaw/config.json`)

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

> **新功能**: `model_list` 配置格式支持零代码添加 provider。详见[模型配置](providers.zh.md#模型配置-model_list)章节。
> `request_timeout` 为可选项，单位为秒。若省略或设置为 `<= 0`，PicoClaw 使用默认超时（120 秒）。

**3. 获取 API Key**

* **LLM 提供商**: [OpenRouter](https://openrouter.ai/keys) · [Zhipu](https://open.bigmodel.cn/usercenter/proj-mgmt/apikeys) · [Anthropic](https://console.anthropic.com) · [OpenAI](https://platform.openai.com) · [Gemini](https://aistudio.google.com/api-keys)
* **网络搜索** (可选):
  * [Tavily](https://tavily.com) - 专为 AI Agent 优化 (1000 请求/月)
  * SerpAPI - Google 网页与图片搜索（需要 API Key）
  * [DeepSeek 搜索](https://api-docs.deepseek.com/zh-cn/guides/search/) - 按成功请求计费

> **注意**: 完整的配置模板请参考 `config.example.json`。

**4. 对话 (Chat)**

```bash
picoclaw agent -m "2+2 等于几？"
```

就是这样！您在 2 分钟内就拥有了一个可工作的 AI 助手。

---
