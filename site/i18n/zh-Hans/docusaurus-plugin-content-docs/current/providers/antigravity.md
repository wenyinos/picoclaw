---
id: antigravity
title: Antigravity（Google Cloud Code Assist）
---

# Antigravity（Google Cloud Code Assist）

`antigravity` 使用 Google OAuth，而不是 API Key，适用于具备 Cloud Code Assist 权限的 Google 账号。

## 登录

```bash
picoclaw auth login --provider antigravity
```

命令会打开浏览器完成 OAuth，并把凭证保存到 `<PICOCLAW_HOME>/auth.json`（默认 `~/.picoclaw/auth.json`）。

无头服务器或容器中：

```bash
picoclaw auth login --provider antigravity --device-code
# 或手动打开打印出的 URL
picoclaw auth login --provider antigravity --no-browser
```

如果浏览器跳转到服务器无法访问的 `localhost` 地址，把地址栏中的完整跳转 URL 复制回终端。PicoClaw 会提取授权码并完成登录。

## 配置模型

登录流程会在模型列表为空时自动添加 `antigravity` 条目。手动配置示例：

```json
{
  "model_list": [
    {
      "model_name": "antigravity-gemini",
      "provider": "antigravity",
      "model": "gemini-3-flash",
      "auth_method": "oauth"
    }
  ],
  "agents": {
    "defaults": {
      "model_name": "antigravity-gemini"
    }
  }
}
```

该 Provider 不支持自定义 `api_base`，请求固定发往 Cloud Code Assist 端点。

## 查看状态与模型

```bash
picoclaw auth status
picoclaw auth models
```

`auth status` 显示 OAuth 凭证是否存在及过期时间；`auth models` 查询当前账号可用的模型与配额。

## 无头部署

- 从登录成功的机器复制 `auth.json`，或在服务器上运行 device-code 流程。
- `auth.json` 包含 OAuth 凭证，必须保密。
- PicoClaw 会自动刷新 token；刷新失败时重新运行 `auth login`。
- 不想编辑 `config.json` 时，可用 `PICOCLAW_AGENTS_DEFAULTS_MODEL_NAME` 设置默认模型。

## 常见问题

| 现象 | 处理 |
| --- | --- |
| `not logged in to Google Antigravity` | 运行 `picoclaw auth login --provider antigravity` |
| 浏览器跳转无法到达服务器 | 使用 `--device-code`，或把最终跳转 URL 粘贴回终端 |
| 模型列表为空 | 运行 `picoclaw auth models`；账号可能没有 Cloud Code Assist 权限 |
| 长时间空闲后请求失败 | 重新认证以刷新 token |

配额与用量见 [Antigravity 用量](./antigravity-usage.md)。
