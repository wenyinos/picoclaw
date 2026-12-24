---
id: docker
title: Docker 部署
---

# Docker 部署

使用 Docker Compose 运行 PicoClaw，无需本地安装任何依赖。

## Docker Compose 配置

Compose 使用本仓库源码构建本地镜像
（`picoclaw-local:agent`、`picoclaw-local:gateway`、`picoclaw-local:launcher`），
不再使用上游 `docker.io/sipeed/picoclaw` 镜像；更新时执行 `docker compose ... build`
或 `up --build` 本地重建。

```bash
# 1. 克隆仓库
git clone https://github.com/wenyinos/picoclaw.git
cd picoclaw

# 2. 创建非 root 运行时 UID（默认 1000:1000）可写的数据目录
mkdir -p docker/data
sudo chown -R 1000:1000 docker/data

# 3. 首次运行 — 自动生成 docker/data/config.json 后退出
docker compose -f docker/docker-compose.yml --profile gateway up --build
# 容器输出 "First-run setup complete." 后停止。

# 4. 设置 API Key
vim docker/data/config.json   # 填入模型 API Key、机器人 Token 等

# 5. 启动
docker compose -f docker/docker-compose.yml --profile gateway up -d
```

:::tip Docker 网络
默认情况下，网关监听 `127.0.0.1`。设置 `PICOCLAW_GATEWAY_HOST=0.0.0.0`（在环境变量或 config.json 中）以暴露到 Docker 宿主机网络。
:::

:::note 网关 Profile
`gateway` profile 仅提供 Webhook 处理（包括启用时的 Pico 通道）和健康检查端点。不提供通用 REST 聊天接口。启动器模式在 18800 端口提供浏览器 UI。
:::

:::info 重启策略
网关和启动器服务使用 `restart: unless-stopped`，因此在崩溃或系统重启后会自动重启，除非被明确停止。
:::

## 启动器模式（Web 控制台）

启动器提供基于浏览器的配置界面，监听端口 **18800**：

```bash
docker compose -f docker/docker-compose.yml --profile launcher up -d --build
```

打开 `http://localhost:18800` 即可管理模型、渠道和网关进程。宿主机端口默认绑定
`127.0.0.1`（可用 `PICOCLAW_LAUNCHER_BIND` 修改宿主机绑定地址；容器内部监听
`0.0.0.0`）。

:::warning Dashboard 密码

首次启动打开 `/launcher-setup`，粘贴一次性设置令牌：容器内令牌写入
`$PICOCLAW_HOME/launcher-setup-token`（bind mount 对应
`docker/data/launcher-setup-token`，权限 0600），也可通过环境变量
`PICOCLAW_LAUNCHER_SETUP_TOKEN` 提供。API 客户端使用
`X-PicoClaw-Setup-Token` 请求头（或 JSON 的 `bootstrap_token`）。密码创建后令牌
文件会被删除。控制台不再支持 `PICOCLAW_LAUNCHER_TOKEN` 或 `?token=` 登录。请保持
默认回环绑定；不要把 launcher 暴露到不受信任的网络或公网；如需暴露，请使用 TLS
和额外的访问层（反向代理、VPN 等）。
:::

## Agent 模式

```bash
# 单次提问
docker compose -f docker/docker-compose.yml run --rm picoclaw-agent -m "1+1 等于几？"

# 交互模式
docker compose -f docker/docker-compose.yml run --rm picoclaw-agent
```

## 构建元数据与版本核验

构建前可导出 `PICOCLAW_VERSION`、`PICOCLAW_GIT_COMMIT`、`PICOCLAW_BUILD_TIME`；
Compose 会把它们作为 `VERSION`、`GIT_COMMIT`、`BUILD_TIME` 构建参数传给两个
Dockerfile。部署后运行以下命令核验镜像与构建标识：

```bash
docker compose -f docker/docker-compose.yml exec picoclaw-gateway picoclaw version
# 启动器：在 Dashboard 查看版本（由 /api/system/version 提供），或直接检查镜像内二进制：
docker compose -f docker/docker-compose.yml run --rm --entrypoint picoclaw picoclaw-launcher version
```

启动器镜像内嵌相同的构建元数据，并优先使用 gateway 二进制的 `picoclaw version`
输出作为版本显示。

## 更新

源码或构建参数变化后本地重建镜像；本 fork 的本地镜像链没有 `docker compose pull`
步骤。

```bash
docker compose -f docker/docker-compose.yml build
docker compose -f docker/docker-compose.yml --profile gateway up -d
```

## 非 root 运行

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

## 快速开始

### 1. 初始化

```bash
picoclaw onboard
```

### 2. 配置 `~/.picoclaw/config.json`

#### 模型列表

添加一个或多个模型提供商：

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

#### 网络搜索工具（可选）

为 Agent 配置网络搜索提供商：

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

**获取 API Key：**

| 服务 | 链接 |
| --- | --- |
| Tavily | [tavily.com](https://tavily.com)（每月 1000 次免费查询） |
| DeepSeek 搜索 | [api-docs.deepseek.com](https://api-docs.deepseek.com/zh-cn/guides/search/) |
| SerpAPI | [serpapi.com](https://serpapi.com/) |

### 3. 开始对话

```bash
picoclaw agent -m "总结一下最新的 Rust 版本更新"
```
