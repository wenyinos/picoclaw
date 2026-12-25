---
id: matrix
title: Matrix
sidebar_label: Matrix
---

# Matrix

Matrix uses the Client-Server API with long polling. It supports text, HTML,
threads, media, edit-based streaming, typing and reactions.

## Configuration

```json
{
  "channel_list": {
    "matrix": {
      "enabled": true,
      "type": "matrix",
      "settings": {
        "homeserver": "https://matrix.org",
        "user_id": "@picoclaw:matrix.org",
        "access_token": "syt_...",
        "e2ee_mode": "off",
        "threads_mode": "inherit",
        "trigger_on_reply": "never"
      }
    }
  }
}
```

Use `password` instead of `access_token` to log in with `m.login.password`.

## Behavior

- Group rooms respond only to mentions or commands; direct rooms answer all.
- Thread replies use `m.relates_to` with `rel_type: m.thread`.
- Images/files use the media API; images fall back to `m.file` on rejection.
- Streaming sends a placeholder and edits it with throttling.

## E2EE

`e2ee_mode` supports `off`, `optional` and `required`. Encrypted rooms use
Olm/Megolm through the pure-Go goolm implementation (included in the default
build).

- `optional` enables crypto when possible and continues with plaintext rooms if
  it fails; `required` refuses to start on failure.
- The crypto store is saved to `crypto_database_path` (default
  `<workspace>/matrix-crypto.gob`, mode 0600). Set `crypto_passphrase` to
  control the pickle key; empty uses a token-derived key with a warning.
- In 1.1.0, encrypted rooms support text, notice, image, file, audio and video
  events. Media is encrypted with AES-256-CTR and uploaded
  as ciphertext; the event carries a `file` object instead of a plaintext `url`.
  Plaintext media is rejected before encryption.
- Device verification, key backup, SSSS and cross-signing UI are not provided.

## Quoted messages

Quoted-message context is not yet forwarded to the model for this channel. The current turn contains only the user's reply text; the skipped channel is tracked in `docs/design/im-reply-reference-followup.zh.md`.
