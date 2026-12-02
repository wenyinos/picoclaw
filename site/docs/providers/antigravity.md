---
id: antigravity
title: Antigravity (Google Cloud Code Assist)
---

# Antigravity (Google Cloud Code Assist)

`antigravity` uses Google OAuth instead of an API key. It is intended for Google
accounts with Cloud Code Assist access.

## Sign in

```bash
picoclaw auth login --provider antigravity
```

The command opens a browser for OAuth. It stores credentials in
`<PICOCLAW_HOME>/auth.json` (default `~/.picoclaw/auth.json`).

For a headless server or a container:

```bash
picoclaw auth login --provider antigravity --device-code
# or open the printed URL manually
picoclaw auth login --provider antigravity --no-browser
```

If the browser redirects to a `localhost` URL that cannot load on the server, copy the
full redirect URL from the address bar and paste it back into the waiting terminal.
PicoClaw extracts the authorization code and completes the flow.

## Configure a model

The login flow adds an `antigravity` model entry when the list is empty. A manual entry
looks like:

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

`api_base` is not configurable for this provider; requests go to the Cloud Code Assist
endpoint.

## Check status and models

```bash
picoclaw auth status
picoclaw auth models
```

`auth status` reports whether the OAuth credential is present and when it expires.
`auth models` queries the provider for the models and quotas available to the signed-in
account.

## Headless deployments

- Copy `auth.json` from a machine where login succeeded, or run the device-code flow on
  the server.
- Keep `auth.json` private (it contains OAuth credentials).
- Tokens are refreshed by PicoClaw; if refresh fails, run `auth login` again.
- Set the default model with `PICOCLAW_AGENTS_DEFAULTS_MODEL_NAME` if you do not want to
  edit `config.json`.

## Troubleshooting

| Symptom | Action |
| --- | --- |
| `not logged in to Google Antigravity` | Run `picoclaw auth login --provider antigravity` |
| Browser redirect cannot reach the server | Use `--device-code`, or paste the final redirect URL into the terminal |
| Model list is empty | Run `picoclaw auth models`; the account may not have Cloud Code Assist access |
| Requests fail after a long idle period | Re-authenticate so the token can refresh |

See [Antigravity usage](./antigravity-usage.md) for quota and usage reporting.
