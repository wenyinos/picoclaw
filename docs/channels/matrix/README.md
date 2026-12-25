# Matrix

The Matrix channel uses the Client-Server API with long polling. It supports
text, HTML formatting, threads, media upload/download, edit-based streaming,
typing and reactions.

## Configuration

```json
{
  "channel_list": {
    "matrix": {
      "enabled": true,
      "type": "matrix",
      "allow_from": [],
      "settings": {
        "homeserver": "https://matrix.org",
        "user_id": "@picoclaw:matrix.org",
        "access_token": "syt_...",
        "e2ee_mode": "off",
        "threads_mode": "inherit",
        "trigger_on_reply": "never",
        "sync_store_path": "matrix-sync.json"
      }
    }
  }
}
```

`access_token` may be omitted when `password` is set; PicoClaw will log in with
`m.login.password`.

## Behavior

- Group rooms only wake the bot on an explicit mention (user ID localpart) or a
  command. `trigger_on_reply` can be `never`, `any` or `bot-only`.
- Direct rooms answer every message.
- Messages are sent as `m.text` with an HTML fallback. Thread replies use
  `m.relates_to` with `rel_type: m.thread`.
- Images/files are uploaded with the media API; images fall back to `m.file`
  when the platform rejects them.
- Edits use `m.replace`; streaming sends a placeholder and edits it with
  throttling.
- The sync token is persisted to `sync_store_path` (mode 0600).

## E2EE

`e2ee_mode` supports `off`, `optional` and `required`. Encrypted rooms use
Olm/Megolm through the pure-Go goolm implementation; the default build includes
the `goolm` tag.

- `optional` enables crypto when possible and continues with plaintext rooms if
  it fails.
- `required` refuses to start when crypto initialization fails.
- The crypto store is saved to `crypto_database_path` (default
  `<workspace>/matrix-crypto.gob`, mode 0600). Set `crypto_passphrase` to
  control the pickle key; when empty a token-derived key is used with a warning.
- In 1.1.0, encrypted rooms support text, notice, image, file, audio and video
  events. Media is encrypted with AES-256-CTR and uploaded
  as ciphertext; the event carries a `file` object instead of a plaintext `url`.
  A plaintext media event is rejected before encryption, so an attachment is
  never sent unencrypted.
- Device verification, key backup, SSSS and cross-signing UI are not provided.

## Quoted messages

Quoted-message context is not yet forwarded to the model for this channel. The current turn contains only the user's reply text; the skipped channel is tracked in `docs/design/im-reply-reference-followup.zh.md`.
