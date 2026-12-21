package seahorse

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewEngine_Permissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "seahorse-db")
	dbPath := filepath.Join(dir, "short.db")

	engine, err := NewEngine(Config{DBPath: dbPath}, nil)
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, engine.Close())
	}()

	dirInfo, err := os.Stat(dir)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())

	dbInfo, err := os.Stat(dbPath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), dbInfo.Mode().Perm())
}
