---
id: deltachat
title: Delta Chat
---

# Delta Chat

Delta Chat is an email-based, end-to-end encrypted messenger. PicoClaw talks to a local
`deltachat-rpc-server` process over JSON-RPC on stdio; the mailbox credentials stay in
the Delta Chat account store.

## Prerequisites

- A `deltachat-rpc-server` binary available on the host.
- An existing Delta Chat account, or a chatmail address that can be created on first
  run.

## Configuration

```json
{
  "channel_list": {
    "deltachat": {
      "enabled": true,
      "type": "deltachat",
      "group_trigger": { "mention_only": true },
      "settings": {
        "email": "@nine.testrun.org",
        "display_name": "PicoClaw Bot",
        "rpc_server_path": "/usr/local/bin/deltachat-rpc-server",
        "data_dir": "~/.picoclaw/workspace/deltachat"
      }
    }
  }
}
```

A full email address selects an already configured account. A first-run marker such as
`@nine.testrun.org` creates a chatmail account and reports the full address to save.

## Settings

| Field | Type | Description |
| --- | --- | --- |
| `email` | string | Account email, or a chatmail first-run marker |
| `display_name` | string | Profile display name |
| `avatar_image` | string | Profile avatar path |
| `data_dir` | string | Delta Chat account data directory |
| `rpc_server_path` | string | Path to `deltachat-rpc-server` |
| `invite_link` | string | Optional invite link to join |
| `allow_crosspost` | bool | Allow cross-posted messages |
| `password` | string | Legacy PicoClaw-managed mailbox password |

`imap_server`, `imap_port`, `smtp_server` and `smtp_port` are legacy fields for
PicoClaw-managed mailbox configuration.
