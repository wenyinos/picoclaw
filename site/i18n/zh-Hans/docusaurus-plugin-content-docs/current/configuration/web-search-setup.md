---
id: web-search-setup
title: 网络搜索配置
---

# 网络搜索配置

Launcher 提供 Web Search 设置页。也可以通过 `config.json` 与 `.security.yml` 配置；两种方式写入相同字段。

## 配置方式：`config.json` + `.security.yml`

在 schema v3 下，将结构配置放在 `config.json`，将密钥放在 `.security.yml`。

编辑 `~/.picoclaw/config.json`：

```json
{
  "tools": {
    "web": {
      "sogou": {
        "enabled": true,
        "max_results": 5
      },
      "tavily": {
        "enabled": true,
        "max_results": 5
      }
    }
  }
}
```

然后在 `~/.picoclaw/.security.yml` 中填写密钥：

```yaml
web:
  tavily:
    api_keys:
      - "YOUR_TAVILY_API_KEY"
```

申请 Key：
- [Tavily API](https://tavily.com)（每月 1000 次免费查询）
- [DeepSeek 搜索](https://api-docs.deepseek.com/zh-cn/guides/search/)（按成功请求计费）
- 搜狗搜索无需 Key，默认启用

完整 Web 工具选项见[工具配置](./tools.md)。
