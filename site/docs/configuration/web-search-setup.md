---
id: web-search-setup
title: Web Search Setup
---

# Web Search Setup

Without web search, many real tasks (latest news, links, fact checking) are hard to use.
Configure one search engine during initial setup.

The launcher provides a Web Search settings page. You can also configure search through `config.json` and `.security.yml`; both paths write the same fields.

## Configuration: `config.json` + `.security.yml`

In schema v3, keep structure in `config.json` and store real keys in `.security.yml`.

Edit `~/.picoclaw/config.json`:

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

Then put secrets in `~/.picoclaw/.security.yml`:

```yaml
web:
  tavily:
    api_keys:
      - "YOUR_TAVILY_API_KEY"
```

Get keys:
- [Tavily API](https://tavily.com) (1,000 free queries/month)
- [DeepSeek Search](https://api-docs.deepseek.com/zh-cn/guides/search/) (paid per successful request)
- Sogou requires no key and is enabled by default

For the full web tool options, see [Tools Configuration](./tools.md).
