# Voice synthesis

PicoClaw 0.8.0 adds a global voice-synthesis configuration page and per-channel voice authorization. The feature is explicit: enabling voice does not automatically convert every assistant reply into audio. The model invokes the `send_tts` tool when speech is requested.

## Configure a provider

Open **Voice** in the dashboard. Both providers keep independent profiles, but only one is active at a time.

### MiMo

| Field | Required | Notes |
|---|---|---|
| Base URL | yes | Full API base, for example `https://api.xiaomimimo.com/v1`; the adapter appends `/chat/completions` |
| Model | yes | Editable, for example `mimo-v2.5-tts` |
| Design model | for design mode | Editable, for example `mimo-v2.5-tts-voicedesign` |
| Default voice | yes | Editable; `mimo_default` is the suggested default |
| API Key | yes | Write-only; stored in `.security.yml` |

MiMo supports three modes:

- `preset`: synthesize with a preset voice.
- `style`: pass a natural-language style instruction in the `user` message.
- `design`: describe a new voice in text; this uses the separate design model and does not accept a voice ID.

The target text remains in the `assistant` message. For design mode, text-preview optimization can omit the target text; when MiMo returns `final_text_preview`, that text accompanies the audio.

### Qwen-Audio-TTS

| Field | Required | Notes |
|---|---|---|
| Base URL | yes | Must be the full public base ending in `/compatible-mode/v1`, for example `https://dashscope.aliyuncs.com/compatible-mode/v1` |
| Model | yes | Editable, for example `qwen-audio-3.1-tts-flash` |
| Default voice | yes | Editable, for example `longanhuan_v3.1` |
| API Key | yes | Write-only; stored in `.security.yml` |

Qwen-Audio-TTS uses its native non-streaming protocol. The provider maps the configured `/compatible-mode/v1` base to the single native endpoint `/api/v1/services/audio/tts/SpeechSynthesizer`; it does not call `/chat/completions` or `/audio/speech`, does not generate Workspace-specific hosts, and does not retry another endpoint.

Qwen supports `preset` and `style`. It does not support the MiMo inline design mode, which is a separate voice-resource API in Qwen.

Both providers output MP3. Qwen returns an audio URL; PicoClaw downloads it immediately, validates the actual MP3 content, stores it through the media store, and only then sends it to channels.

## Enable channels

Every channel is disabled for voice by default, including QQ.

1. Configure and enable voice on the **Voice** page.
2. Open a channel settings page.
3. Enable **Allow voice replies**.

Channels that cannot deliver audio keep the switch visible but disabled. The dashboard capability hint is not a security boundary: every `send_tts` call rechecks the global switch, the channel's `voice_enabled` flag, and the live channel's media-sender capability before contacting a provider.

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
          "optimize_text_preview": false
        },
        "qwen-audio-tts": {
          "base_url": "https://dashscope.aliyuncs.com/compatible-mode/v1",
          "model": "qwen-audio-3.1-tts-flash",
          "default_mode": "preset",
          "default_voice": "longanhuan_v3.1",
          "default_instruction": "",
          "sample_rate": 24000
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

## Output and cleanup

- Both providers use non-streaming MP3.
- The QQ adapter parses MP3 duration for CBR and VBR files.
- QQ sends audio up to 60 seconds as a voice message. Longer or unparseable audio falls back to a file attachment.
- Generated audio uses the shared media cleanup policy. Expired, unregistered `tts-*.mp3` files are also removed without deleting other media.

## Boundaries

Version 0.8.0 does not support voice cloning, Qwen3-TTS, Qwen inline voice design, automatic voice for every reply, or automatic splitting of long audio into multiple voice messages.
