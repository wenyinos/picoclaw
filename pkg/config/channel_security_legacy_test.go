package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTestConfig(t *testing.T, raw string) *Config {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatalf("WriteFile(): %v", err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig(): %v", err)
	}
	return cfg
}

// TestLegacyChannelSecuritySettingsStillLoad verifies configs written before
// the MaixCam device auth, MQTT TLS, and Email authentication fields were
// added still pass strict unknown-field validation.
func TestLegacyChannelSecuritySettingsStillLoad(t *testing.T) {
	cfg := writeTestConfig(t, `{
		"version": 3,
		"channel_list": {
			"maixcam": {
				"enabled": false,
				"type": "maixcam",
				"settings": {"host": "0.0.0.0", "port": 18790}
			},
			"mqtt": {
				"enabled": false,
				"type": "mqtt",
				"settings": {"broker": "tcp://localhost:1883", "agent_id": "assistant"}
			},
			"email": {
				"enabled": false,
				"type": "email",
				"settings": {
					"imap_host": "imap.example.com",
					"imap_port": 993,
					"imap_tls": true,
					"smtp_host": "smtp.example.com",
					"smtp_port": 465,
					"smtp_ssl": true,
					"username": "bot@example.com",
					"folder": "INBOX",
					"poll_interval_secs": 30
				}
			}
		}
	}`)

	maixCam, err := cfg.Channels["maixcam"].GetDecoded()
	if err != nil {
		t.Fatalf("decode maixcam: %v", err)
	}
	if got, ok := maixCam.(*MaixCamSettings); !ok || got.Host != "0.0.0.0" || got.Port != 18790 || len(got.Devices) != 0 {
		t.Fatalf("maixcam settings = %#v", maixCam)
	}

	mqttSettings, err := cfg.Channels["mqtt"].GetDecoded()
	if err != nil {
		t.Fatalf("decode mqtt: %v", err)
	}
	if got, ok := mqttSettings.(*MQTTSettings); !ok || got.Broker != "tcp://localhost:1883" || got.AgentID != "assistant" ||
		got.TLSCAFile != "" || got.TLSClientCertFile != "" || got.TLSClientKeyFile != "" {
		t.Fatalf("mqtt settings = %#v", mqttSettings)
	}

	emailSettings, err := cfg.Channels["email"].GetDecoded()
	if err != nil {
		t.Fatalf("decode email: %v", err)
	}
	if got, ok := emailSettings.(*EmailSettings); !ok || got.IMAPHost != "imap.example.com" || got.AuthservID != "" {
		t.Fatalf("email settings = %#v", emailSettings)
	}
}

func TestNewChannelSecuritySettingsLoad(t *testing.T) {
	cfg := writeTestConfig(t, `{
		"version": 3,
		"channel_list": {
			"maixcam": {
				"enabled": false,
				"type": "maixcam",
				"settings": {
					"host": "127.0.0.1",
					"port": 18790,
					"devices": [
						{"device_id": "cam-1", "secret": "cam-secret"}
					]
				}
			},
			"mqtt": {
				"enabled": false,
				"type": "mqtt",
				"settings": {
					"broker": "ssl://broker.example:8883",
					"agent_id": "assistant",
					"tls_ca_file": "/tmp/ca.pem",
					"tls_client_cert_file": "/tmp/client.pem",
					"tls_client_key_file": "/tmp/client.key"
				}
			},
			"email": {
				"enabled": false,
				"type": "email",
				"settings": {
					"imap_host": "imap.example.com",
					"smtp_host": "smtp.example.com",
					"username": "bot@example.com",
					"authserv_id": "mx.example.com",
					"allowed_auth_results": ["dmarc", "dkim", "spf"]
				}
			}
		}
	}`)

	maixCam, err := cfg.Channels["maixcam"].GetDecoded()
	if err != nil {
		t.Fatalf("decode maixcam: %v", err)
	}
	gotMaix, ok := maixCam.(*MaixCamSettings)
	if !ok || len(gotMaix.Devices) != 1 || gotMaix.Devices[0].DeviceID != "cam-1" ||
		gotMaix.Devices[0].Secret.String() != "cam-secret" {
		t.Fatalf("maixcam settings = %#v", maixCam)
	}

	mqttSettings, err := cfg.Channels["mqtt"].GetDecoded()
	if err != nil {
		t.Fatalf("decode mqtt: %v", err)
	}
	gotMQTT, ok := mqttSettings.(*MQTTSettings)
	if !ok || gotMQTT.TLSCAFile != "/tmp/ca.pem" || gotMQTT.TLSClientCertFile != "/tmp/client.pem" ||
		gotMQTT.TLSClientKeyFile != "/tmp/client.key" {
		t.Fatalf("mqtt settings = %#v", mqttSettings)
	}

	emailSettings, err := cfg.Channels["email"].GetDecoded()
	if err != nil {
		t.Fatalf("decode email: %v", err)
	}
	gotEmail, ok := emailSettings.(*EmailSettings)
	if !ok || gotEmail.AuthservID != "mx.example.com" || len(gotEmail.AllowedAuthResults) != 3 {
		t.Fatalf("email settings = %#v", emailSettings)
	}
}
