# Email (IMAP + SMTP)

The Email channel polls an IMAP folder for unseen messages and replies through
SMTP. Text, HTML fallback and attachments are supported.

## Configuration

```json
{
  "channel_list": {
    "email": {
      "enabled": true,
      "type": "email",
      "allow_from": ["boss@example.com"],
      "settings": {
        "imap_host": "imap.example.com",
        "imap_port": 993,
        "imap_tls": true,
        "smtp_host": "smtp.example.com",
        "smtp_port": 465,
        "smtp_ssl": true,
        "username": "bot@example.com",
        "password": "app-password",
        "from": "bot@example.com",
        "folder": "INBOX",
        "poll_interval_secs": 30,
        "subject_prefix": "[PicoClaw] ",
        "max_attachment_bytes": 10485760
      }
    }
  }
}
```

## Behavior

- Only `UNSEEN` messages are processed; each successful message is marked
  `\Seen`.
- The first start records the current `UIDNEXT` and does not backfill history.
- `allow_from` restricts senders by email address.
- `text/plain` is preferred; HTML is reduced to text when needed.
- Attachments are decoded into the shared media store and passed to the agent.
- Replies preserve `In-Reply-To` / `References` for threading.

## Notes

- `imap_tls` uses implicit TLS (usually port 993); `imap_starttls` upgrades a plaintext connection.
- `smtp_ssl` uses implicit TLS (usually port 465); `smtp_starttls` upgrades plain SMTP.
- The minimal IMAP client supports `LOGIN`, not `AUTHENTICATE PLAIN`.
- Passwords belong in `.security.yml` or an app password.
