package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadSaveConfig_MigratesElevenLabsAndMatrixPassphrase(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.json")

	legacyJSON := `{
  "version": 3,
  "voice": {
    "model_name": "whisper-1",
    "elevenlabs_api_key": "el-legacy-secret"
  },
  "channel_list": {
    "matrix": {
      "enabled": true,
      "type": "matrix",
      "settings": {
        "homeserver": "https://matrix.example.com",
        "user_id": "@bot:example.com",
        "crypto_passphrase": "mx-legacy-pass"
      }
    }
  }
}`
	require.NoError(t, os.WriteFile(configPath, []byte(legacyJSON), 0o600))

	cfg, err := LoadConfig(configPath)
	require.NoError(t, err)

	assert.Equal(t, "el-legacy-secret", cfg.Voice.ElevenLabsAPIKey.String())

	matrixCfg := cfg.Channels.GetByType(ChannelMatrix)
	require.NotNil(t, matrixCfg)
	matrixSettings, err := matrixCfg.GetDecoded()
	require.NoError(t, err)
	ms, ok := matrixSettings.(*MatrixSettings)
	require.True(t, ok)
	assert.Equal(t, "mx-legacy-pass", ms.CryptoPassphrase.String())

	// SaveConfig must strip plaintext secrets from config.json and store them in .security.yml.
	require.NoError(t, SaveConfig(configPath, cfg))

	savedJSON, err := os.ReadFile(configPath)
	require.NoError(t, err)
	assert.NotContains(t, string(savedJSON), "el-legacy-secret")
	assert.NotContains(t, string(savedJSON), "mx-legacy-pass")

	secPath := SecurityPath(configPath)
	secData, err := os.ReadFile(secPath)
	require.NoError(t, err)
	assert.Contains(t, string(secData), "elevenlabs_api_key")
	assert.Contains(t, string(secData), "crypto_passphrase")

	// Reloading must restore both secrets accurately.
	reloaded, err := LoadConfig(configPath)
	require.NoError(t, err)
	assert.Equal(t, "el-legacy-secret", reloaded.Voice.ElevenLabsAPIKey.String())
	assert.Equal(t, "whisper-1", reloaded.Voice.ModelName)

	reloadedMatrix := reloaded.Channels.GetByType(ChannelMatrix)
	require.NotNil(t, reloadedMatrix)
	reloadedSettings, err := reloadedMatrix.GetDecoded()
	require.NoError(t, err)
	rms, ok := reloadedSettings.(*MatrixSettings)
	require.True(t, ok)
	assert.Equal(t, "mx-legacy-pass", rms.CryptoPassphrase.String())
}

func TestSensitiveDataReplacer_FiltersMCPHeadersAndSensitiveEnv(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Tools.MCP.Servers = map[string]MCPServerConfig{
		"demo": {
			Enabled: true,
			URL:     "https://mcp.example.com",
			Headers: map[string]string{
				"Authorization": "Bearer mcp-header-secret-123",
			},
			Env: map[string]string{
				"API_KEY":   "mcp-env-api-key-456",
				"LOG_LEVEL": "debug-level-value",
			},
		},
	}

	replacer := cfg.SensitiveDataReplacer()
	filtered := replacer.Replace(
		"auth=Bearer mcp-header-secret-123 key=mcp-env-api-key-456 level=debug-level-value",
	)
	assert.NotContains(t, filtered, "mcp-header-secret-123")
	assert.NotContains(t, filtered, "mcp-env-api-key-456")
	assert.Contains(t, filtered, "level=debug-level-value")
	assert.Contains(t, filtered, "[FILTERED]")
}
