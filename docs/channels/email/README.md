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
        "max_attachment_bytes": 10485760,
        "authserv_id": "mx.example.com",
        "allowed_auth_results": ["dmarc", "dkim", "spf"]
      }
    }
  }
}
```

## Behavior

- `authserv_id` is required and names the local mail gateway whose
  `Authentication-Results` headers are trusted (`PICOCLAW_CHANNELS_EMAIL_AUTHSERV_ID`).
- Every required method in `allowed_auth_results` (default `dmarc`, `dkim`, `spf`;
  `PICOCLAW_CHANNELS_EMAIL_ALLOWED_AUTH_RESULTS`) must report `pass` and its
  authenticated domain must align with the canonical `From` domain. SPF is
  checked against `smtp.mailfrom`. Missing, forged-by-another-hop or unaligned
  results are rejected before the sender enters a trusted session, even if the
  `From` address matches `allow_from`.
- Only a single well-formed mailbox `From` is accepted.
- Only `UNSEEN` messages are processed; each successful message is marked
  `\Seen`.
- The first start records the current `UIDNEXT` and does not backfill history.
- `allow_from` restricts senders by email address after authentication passes.
- `text/plain` is preferred; HTML is reduced to text when needed.
- Attachments are decoded into the shared media store and passed to the agent.
- Replies preserve `In-Reply-To` / `References` for threading.

## Notes

- Your mail gateway must add the trusted `Authentication-Results` header; do
  not trust a header supplied by the remote sender.
- `imap_tls` uses implicit TLS (usually port 993); `imap_starttls` upgrades a plaintext connection.
- `smtp_ssl` uses implicit TLS (usually port 465); `smtp_starttls` upgrades plain SMTP.
- The minimal IMAP client supports `LOGIN`, not `AUTHENTICATE PLAIN`.
- Passwords belong in `.security.yml` or an app password.
