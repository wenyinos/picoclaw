# Voice synthesis

PicoClaw 1.1.0 keeps the global voice-synthesis page and per-channel voice authorization, and corrects Telegram delivery: MP3 output from `send_tts` is sent as a native voice note without transcoding. Voice remains explicit: enabling a channel does not convert every assistant reply into audio; the model invokes `send_tts`.

## Configure a provider

Open **Voice** in the dashboard. Each provider keeps an independent profile, but only one is active at a time.

Use **Test configuration** to make one short non-streaming synthesis with the values
currently in the form. The test does not save the configuration or return the audio; it
reports whether the provider, credentials and MP3 response are valid. After saving, use
**Restart Gateway** when the dashboard requests a restart.

### MiMo

| Field | Required | Notes |
|---|---|---|
| Base URL | yes | Full API base, for example `https://api.xiaomimimo.com/v1`; the adapter appends `/chat/completions` |
| Model | yes | Editable, for example `mimo-v2.5-tts` |
| Design model | for design mode | Editable, for example `mimo-v2.5-tts-voicedesign` |
| Description source | for design mode | `custom` (custom preset) or `auto` (auto-generate) |
| Default voice | yes | Editable; `mimo_default` is the suggested default |
| API Key | yes | Write-only; stored in `.security.yml` |

MiMo supports three modes:

- `preset`: synthesize with a preset voice.
- `style`: pass a natural-language style instruction in the `user` message.
- `design`: describe a new voice in text; this uses the separate design model and does not accept a voice ID.

Design mode supports two description sources:

- `custom` (custom preset): uses the "Voice design description" below for every design request. Saving or testing fails when the custom preset is empty.
- `auto` (auto-generate): ignores the backend preset. When the model calls `send_tts`, it passes a short `voice_request` and the active text model generates a one-sentence voice description.

The target text remains in the `assistant` message. For design mode, text-preview optimization can omit the target text; when MiMo returns `final_text_preview`, that text accompanies the audio.

In auto-generate mode, PicoClaw asks the active text model for a one-sentence description with a short timeout and no tools; if that call fails, it uses the raw `voice_request` instead of spending extra turns.

### Qwen-Audio-TTS

| Field | Required | Notes |
|---|---|---|
| Base URL | yes | Must be the full public base ending in `/compatible-mode/v1`, for example `https://dashscope.aliyuncs.com/compatible-mode/v1` |
| Model | yes | Editable, for example `qwen-audio-3.1-tts-flash` |
| Default voice | yes | Editable, for example `longanhuan_v3.1` |
| Instruction source | for style mode | `custom` (custom preset) or `auto` (auto-generate) |
| API Key | yes | Write-only; stored in `.security.yml` |

Qwen-Audio-TTS uses its native non-streaming protocol. The provider maps the configured `/compatible-mode/v1` base to the single native endpoint `/api/v1/services/audio/tts/SpeechSynthesizer`; it does not call `/chat/completions` or `/audio/speech`, does not generate Workspace-specific hosts, and does not retry another endpoint.

Qwen supports `preset` and `style`. It does not support the MiMo inline design mode, which is a separate voice-resource API in Qwen.

Style mode supports two instruction sources:

- `custom` (custom preset): uses the default style instruction for every style-mode request. Saving or testing fails when it is empty.
- `auto` (auto-generate): ignores the backend preset. When the model calls `send_tts`, it passes a short `voice_request` and the text model generates a one-sentence style instruction.

Qwen returns an audio URL; PicoClaw downloads it immediately, validates the actual MP3 content, stores it through the media store, and only then sends it to channels.

### Voice Studio

Voice Studio is the Aliyun LingQue platform. The adapter maps the configured origin to the single native endpoint `/v1/tts/synthesize` and sends `Authorization: Bearer <API key>`.

| Field | Required | Notes |
|---|---|---|
| Base URL | yes | Platform origin only, for example `https://convai-platform.aliyuncs.com`; a base URL with a path is rejected |
| Model | yes | Editable, for example `cosyvoice-v3-flash` |
| Default voice | yes | Platform voice ID (UUID) from the Voice Studio console, for example `a730c0de-c20e-4645-b7ec-a9668074104e`; a system voice or a cloned voice both work |
| Instruction source | for style mode | `custom` (custom preset) or `auto` (auto-generate) |
| API Key | yes | Write-only; stored in `.security.yml` |

PicoClaw does not perform voice cloning and ships no built-in voice list, because available Voice Studio voice IDs depend on the platform and account. Open the Voice Studio console, pick a system voice or clone a voice, then paste its voice ID (UUID) into **Default voice**.

Voice Studio supports `preset` and `style`. Requests always use `format=mp3` and `sample_rate=24000`; `volume=50`, `rate=1.0` and `pitch=1.0` are fixed defaults. The API returns an audio URL; PicoClaw downloads it immediately, validates the actual MP3 content, stores it through the media store, and only then sends it to channels.

All three providers output MP3.

## Enable channels

Every channel is disabled for voice by default, including QQ.

1. Configure and enable voice on the **Voice** page.
2. Confirm that `send_tts` is enabled on the dashboard **Tools** page. If it is enabled
   without a ready provider, the tool page reports `requires_tts_provider`.
3. Open a channel settings page.
4. Enable **Allow voice replies**.

Channels that cannot deliver audio keep the switch visible but disabled. The dashboard capability hint is not a security boundary: every `send_tts` call rechecks the global switch, the channel's `voice_enabled` flag, and the live channel's media-sender capability before contacting a provider.

### Channel delivery formats

| Channel | TTS MP3 delivery |
|---|---|
| Telegram | Native voice note via `SendVoice`; MP3, OGG/OPUS and M4A are accepted without transcoding |
| WeCom | Native voice messages require AMR; MP3 falls back to a file attachment |
| QQ | MP3 up to 60 seconds is sent as a voice message; longer or unparseable audio falls back to a file |
| WeChat (personal) | iLink silently drops bot-direction `voice_item`; TTS MP3 is sent as a file attachment |

Only audio produced by `send_tts` is marked as voice. Ordinary music or forwarded audio remains an audio attachment.

### Voice reply triggers

When a channel allows voice and `send_tts` is available, PicoClaw recognizes explicit voice requests such as "用语音回复", "说给我听", "讲个笑话", "唱个歌", "tell me a joke", and "sing a song", then instructs the model to deliver the whole reply through `send_tts`.

A voice reply does not include a duplicate text message. If voice is disabled for the channel or the tool reports that voice is unavailable, the model falls back to a text reply. Negative instructions such as "不要语音" or "用文字回复" do not trigger voice.

A typical QQ configuration after manual opt-in:

```json
{
  "channel_list": {
    "qq": {
      "enabled": true,
      "type": "qq",
      "voice_enabled": true,
      "settings": {
        "app_id": "YOUR_APP_ID"
      }
    }
  }
}
```

## Configuration

```json
{
  "voice": {
    "tts": {
      "active_provider": "mimo",
      "providers": {
        "mimo": {
          "base_url": "https://api.xiaomimimo.com/v1",
          "model": "mimo-v2.5-tts",
          "design_model": "mimo-v2.5-tts-voicedesign",
          "default_mode": "preset",
          "default_voice": "mimo_default",
          "default_style": "",
          "voice_design": "",
          "voice_design_mode": "custom",
          "optimize_text_preview": false
        },
        "qwen-audio-tts": {
          "base_url": "https://dashscope.aliyuncs.com/compatible-mode/v1",
          "model": "qwen-audio-3.1-tts-flash",
          "default_mode": "preset",
          "default_voice": "longanhuan_v3.1",
          "default_instruction": "",
          "instruction_mode": "custom",
          "sample_rate": 24000,
          "private_host_whitelist": [],
          "allow_private_hosts": false
        },
        "voice-studio": {
          "base_url": "https://convai-platform.aliyuncs.com",
          "model": "cosyvoice-v3-flash",
          "default_mode": "preset",
          "default_voice": "",
          "default_instruction": "",
          "instruction_mode": "custom",
          "sample_rate": 24000,
          "private_host_whitelist": [],
          "allow_private_hosts": false
        }
      }
    }
  },
  "tools": {
    "send_tts": {
      "enabled": true
    },
    "media_cleanup": {
      "enabled": true,
      "max_age_minutes": 30,
      "interval_minutes": 5
    }
  }
}
```

API keys never appear in `config.json`. The dashboard writes them to `.security.yml` with owner-only permissions and only reports whether a key is configured.

The legacy `voice.tts_model_name` and `model_list` path remains supported when no direct `voice.tts.active_provider` is saved. Existing configurations are not migrated automatically.

For Qwen-Audio-TTS and Voice Studio, the provider-returned audio URL is downloaded through the shared network destination guard. Initial URL, redirects (at most 5) and the actual dialed IP are checked; private, loopback, link-local and metadata destinations are blocked by default. Self-hosted audio endpoints must be allowed explicitly with `voice.tts.providers.<id>.private_host_whitelist` (IP/CIDR entries) or `allow_private_hosts: true`. These are `config.json` fields; they are not shown on the current Voice page.


## Speech recognition (ASR)

PicoClaw supports two inbound speech-to-text paths:

1. **Legacy model_list ASR** — set `voice.model_name` to an ASR-capable `model_list` entry (ElevenLabs, Whisper-compatible, or an audio-capable chat model). This is documented in `pkg/audio/asr/README.md` and still works unchanged when `transcribe_audio` is disabled.
2. **Explicit speech provider** — enable the `transcribe_audio` tool card in **Tools → Media & Speech**. When enabled, the provider configured under `tools.transcribe_audio.providers.<id>` takes precedence over `voice.model_name`.

The TeleAI Xing-Audio4.0 provider is pre-filled and editable:

- `tools.transcribe_audio.active_provider`: `teleai` by default.
- Provider profile: `base_url`, `file_path` (non-streaming endpoint), `query_path`, `stream_path` (reserved), `model`, `timeout_seconds` (default 600), `poll_interval_seconds` (default 2), optional `device_uuid`, `public_base_url`.
- Credentials (`api_key`, optional `app_id`) are stored in `.security.yml` (0600), never in `config.json`.
- The `transcribe_audio` tool is **disabled by default** and private-only by default. The dashboard card reports `blocked` / `requires_asr_provider` until an API key is configured.

### Automatic inbound transcription

When `transcribe_audio` is enabled, inbound audio messages are transcribed automatically only if both `tools.transcribe_audio.auto_transcribe_inbound` is true and the tool's chat scope allows the conversation kind (private by default, group/public off). Transcripts replace the `[voice]` / `[audio]` placeholder with `[voice: text]`. Set `voice.echo_transcription=true` to also send a `Transcript: ...` reply.

### Local audio files and the signed media bridge

TeleAI's non-streaming ASR requires a public `file_link`. To transcribe local workspace audio (including automatically downloaded inbound voice), configure `tools.transcribe_audio.providers.teleai.public_base_url` to a gateway origin reachable by the TeleAI service. The gateway then mounts:

- `GET /api/asr-media/{token}` and `HEAD /api/asr-media/{token}`

where `token` is a random 256-bit value valid for 30 minutes and mapped only to audio files registered by the transcriber. Tokens are never logged, only regular files are served, and the route is disabled when `public_base_url` is empty. Leave `public_base_url` empty to accept only public `url` inputs on the `transcribe_audio` tool.

### Boundaries

- Streaming ASR (`stream_path`) is **not wired yet**; transcription uses the non-streaming file endpoint.
- The media bridge is an HTTP route on the existing gateway listener; the gateway must be reachable by TeleAI at `public_base_url`.
- The `transcribe_audio` tool returns text to the model and does not send a chat message by default.
- Disable the tool card to stop all outbound speech requests; credentials remain stored until cleared in the dashboard.

## Output and cleanup

- All three providers use non-streaming MP3.
- Every synthesized MP3 is structurally validated before caching or sending: ID3v2/ID3v1 tags are bounded, frame headers must be valid MPEG Layer III, frames must be contiguous and complete (CBR or VBR), and Xing/Info/VBRI headers must not be truncated. Invalid audio is not stored or delivered.
- Provider HTTP failures are sanitized to provider, status, category (`auth`, `rate_limit`, `transient`, `request`) and an optional request ID; upstream response bodies and secrets are not echoed in errors, logs or the test endpoint.
- Telegram uploads the MP3 directly through `SendVoice`; no audio transcoding is performed.
- WeCom treats only AMR as voice; MP3 and other formats fall back to a file.
- The QQ adapter parses MP3 duration for CBR and VBR files.
- QQ sends audio up to 60 seconds as a voice message. Longer or unparseable audio falls back to a file attachment.
- Generated audio uses the shared media cleanup policy. Expired, unregistered `tts-*.mp3` files are also removed without deleting other media.
- TTS audio is stored under `<workspace>/media`, not the system temporary directory.
- The Voice page exposes **Clean audio cache**, which removes regular `tts-*.mp3` files older than one minute. Manual cleanup and background orphan cleanup match only `tts-*.mp3` regular files: directories, symlinks, other extensions and `.silk` files are kept untouched.

## Boundaries

Since 1.1.2, SILK outbound is removed: QQ sends MP3 as a `file_type=3` voice message and Weixin sends MP3 as a file attachment. It does not support cloning a voice from an uploaded reference audio inside PicoClaw (Voice Studio clones must be created in its console and referenced by voice ID), Qwen3-TTS, Qwen inline voice design, automatic voice for every reply, or automatic splitting of long audio into multiple voice messages. Telegram sends MP3 voice notes directly; MP3 → AMR transcoding for native WeCom voice messages is out of scope. Explicit voice requests such as "讲个笑话" or "唱个歌" trigger `send_tts`, but that is not the same as converting every reply to voice.
