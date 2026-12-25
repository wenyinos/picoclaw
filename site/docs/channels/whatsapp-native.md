---
id: whatsapp-native
title: WhatsApp native
---

# WhatsApp native

`whatsapp_native` talks the WhatsApp Web protocol directly through
[whatsmeow](https://github.com/tulir/whatsmeow). It is a separate channel type from the
bridge-based `whatsapp` channel and is **not compiled in by default**.

## Build requirement

```bash
go build -tags whatsapp_native ./cmd/picoclaw
```

A binary without the tag starts but reports:

```text
whatsapp native not compiled in; build with -tags whatsapp_native
```

Official release binaries may or may not include the tag; check the release notes or
build from source when you need native mode.

## Configure native mode

```json
{
  "channel_list": {
    "whatsapp_native": {
      "enabled": true,
      "type": "whatsapp_native",
      "allow_from": [],
      "settings": {
        "session_store_path": "~/.picoclaw/workspace/whatsapp"
      }
    }
  }
}
```

On first run a QR code is printed to the terminal. Scan it with
WhatsApp → Settings → Linked Devices. The session is stored under
`session_store_path`; when omitted, PicoClaw uses `<workspace>/whatsapp`.

## Configuration reference

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `enabled` | bool | `false` | Enable the channel |
| `session_store_path` | string | `<workspace>/whatsapp` | whatsmeow session directory |
| `allow_from` | array | `[]` | Phone numbers allowed to interact with the bot |
| `reasoning_channel_id` | string | `""` | Route reasoning output to a separate chat |

## Re-pairing

Stop PicoClaw, remove the session directory, and start again:

```bash
rm -rf ~/.picoclaw/workspace/whatsapp
```

## Notes

- Native mode requires more memory and a CGO-free whatsmeow build; it is intended for
  users who cannot run a bridge.
- The plain `whatsapp` type always uses the bridge path. Setting `use_native` on it does
  not select native mode.

## 1.1.0 LID self-chat

The native channel recognises `@lid` self-chat in addition to the phone-number JID. Message edits are disabled for that chat, so the complete answer is sent as a new message instead of leaving a stale placeholder.

## Quoted messages

When a user replies to a message, PicoClaw attaches a one-level quoted-message context to the current turn. Quoted text and author are passed to the model as untrusted reference data; quoted images are downloaded and processed through the normal image limits, while quoted files/audio/video are represented only by kind and filename. Quoted text never participates in command, approval, or question matching.
