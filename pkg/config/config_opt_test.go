package config

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadConfig_LegacyFieldsStillLoad(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PICOCLAW_HOME", dir)

	cfgPath := filepath.Join(dir, "config.json")
	raw := `{
		"version": 3,
		"memory": {
			"enabled": true,
			"private_channels": ["telegram"]
		},
		"channel_list": {
			"qq": {
				"enabled": false,
				"type": "qq",
				"settings": {
					"app_id": "app",
					"app_secret": "secret",
					"voice_silk_enabled": true,
					"voice_max_seconds": 15
				}
			},
			"weixin": {
				"enabled": false,
				"type": "weixin",
				"settings": {
					"token": "wx-token",
					"voice_silk_enabled": true,
					"voice_max_seconds": 30
				}
			}
		}
	}`
	require.NoError(t, os.WriteFile(cfgPath, []byte(raw), 0o600))

	cfg, err := LoadConfig(cfgPath)
	require.NoError(t, err)
	assert.True(t, cfg.Memory.Enabled)
	for _, channelType := range []string{ChannelQQ, ChannelWeixin} {
		bc := cfg.Channels.GetByType(channelType)
		require.NotNil(t, bc, "channel %s missing", channelType)
		_, err := bc.GetDecoded()
		require.NoError(t, err, "channel %s decode failed", channelType)
	}
}

func TestConcurrentLoadConfig_IsolatedResolvers(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()

	require.NoError(t, os.WriteFile(filepath.Join(dirA, "secret.txt"), []byte("secret-from-A"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dirB, "secret.txt"), []byte("secret-from-B"), 0o600))

	cfgJSON := `{
		"version": 3,
		"model_list": [
			{"model_name": "m1", "model": "openai/gpt-4o", "api_base": "https://api.example.com"}
		]
	}`
	secYAML := "model_list:\n  m1:0:\n    api_keys:\n      - file://secret.txt\n"

	pathA := filepath.Join(dirA, "config.json")
	pathB := filepath.Join(dirB, "config.json")
	require.NoError(t, os.WriteFile(pathA, []byte(cfgJSON), 0o600))
	require.NoError(t, os.WriteFile(pathB, []byte(cfgJSON), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dirA, SecurityConfigFile), []byte(secYAML), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dirB, SecurityConfigFile), []byte(secYAML), 0o600))

	var wg sync.WaitGroup
	const workers = 8
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				if (id+j)%2 == 0 {
					cfg, err := LoadConfig(pathA)
					if assert.NoError(t, err) && assert.NotEmpty(t, cfg.ModelList) &&
						assert.NotEmpty(t, cfg.ModelList[0].APIKeys) {
						assert.Equal(t, "secret-from-A", cfg.ModelList[0].APIKeys[0].String())
					}
				} else {
					cfg, err := LoadConfig(pathB)
					if assert.NoError(t, err) && assert.NotEmpty(t, cfg.ModelList) &&
						assert.NotEmpty(t, cfg.ModelList[0].APIKeys) {
						assert.Equal(t, "secret-from-B", cfg.ModelList[0].APIKeys[0].String())
					}
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestConcurrentSensitiveDataReplacer(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ModelList = SecureModelList{
		{
			ModelName: "m1",
			Model:     "openai/gpt-4o",
			APIKeys:   SecureStrings{NewSecureString("super-secret-token-123")},
		},
	}

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := cfg.SensitiveDataReplacer()
			assert.Equal(t, "key=[FILTERED]", r.Replace("key=super-secret-token-123"))
		}()
	}
	wg.Wait()
}

func TestSensitiveDataReplacer_ValueCopyIsolated(t *testing.T) {
	orig := *DefaultConfig()
	orig.ModelList = SecureModelList{
		{
			ModelName: "m1",
			Model:     "openai/gpt-4o",
			APIKeys:   SecureStrings{NewSecureString("orig-secret-111")},
		},
	}

	assert.Equal(t, "k=[FILTERED]", orig.SensitiveDataReplacer().Replace("k=orig-secret-111"))

	copied := orig
	copied.ModelList = SecureModelList{
		{
			ModelName: "m1",
			Model:     "openai/gpt-4o",
			APIKeys:   SecureStrings{NewSecureString("copy-secret-222")},
		},
	}

	assert.Equal(t, "k=[FILTERED]", orig.SensitiveDataReplacer().Replace("k=orig-secret-111"))
	assert.Equal(t, "k=copy-secret-222", orig.SensitiveDataReplacer().Replace("k=copy-secret-222"))

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assert.Equal(t, "k=[FILTERED]", copied.SensitiveDataReplacer().Replace("k=copy-secret-222"))
			assert.Equal(t, "k=orig-secret-111", copied.SensitiveDataReplacer().Replace("k=orig-secret-111"))
		}()
	}
	wg.Wait()
}

func TestConcurrentSaveConfigAndReadModelList(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := DefaultConfig()
	cfg.ModelList = SecureModelList{
		{
			ModelName: "primary",
			Model:     "openai/gpt-4o",
			APIKeys:   SecureStrings{NewSecureString("sk-primary-12345")},
		},
		{
			ModelName: "virtual",
			Model:     "openai/gpt-4o-mini",
			isVirtual: true,
		},
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			assert.NoError(t, SaveConfig(cfgPath, cfg))
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			assert.Len(t, cfg.ModelList, 2)
			assert.Equal(t, "primary", cfg.ModelList[0].ModelName)
			assert.Equal(t, "virtual", cfg.ModelList[1].ModelName)
		}
	}()
	wg.Wait()
}

func BenchmarkLoadConfig(b *testing.B) {
	dir := b.TempDir()
	b.Setenv("PICOCLAW_HOME", dir)

	cfgPath := filepath.Join(dir, "config.json")
	cfgJSON := `{
		"version": 3,
		"agents": {
			"defaults": {
				"model_name": "main",
				"workspace": "workspace"
			}
		},
		"memory": {
			"enabled": true,
			"budget_tokens": 1500
		},
		"model_list": [
			{"model_name": "main", "model": "openai/gpt-4o", "api_base": "https://api.example.com/v1"},
			{"model_name": "fast", "model": "openai/gpt-4o-mini", "api_base": "https://api.example.com/v1"}
		],
		"channel_list": {
			"telegram": {
				"enabled": true,
				"type": "telegram",
				"settings": {"allow_from": ["12345"]}
			}
		}
	}`
	secYAML := `model_list:
  main:0:
    api_keys:
      - bench-key-main
  fast:0:
    api_keys:
      - bench-key-fast
channel_list:
  telegram:
    token: bench-telegram-token
`
	if err := os.WriteFile(cfgPath, []byte(cfgJSON), 0o600); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, SecurityConfigFile), []byte(secYAML), 0o600); err != nil {
		b.Fatal(err)
	}

	// Warm up one load before timing.
	if _, err := LoadConfig(cfgPath); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := LoadConfig(cfgPath); err != nil {
			b.Fatal(err)
		}
	}
}
