package memory

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sipeed/picoclaw/pkg/providers"
)

func TestJSONLStore_Permissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	store, err := NewJSONLStore(dir)
	require.NoError(t, err)

	dirInfo, err := os.Stat(dir)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())

	const sessionKey = "perm-session"
	require.NoError(t, store.AddMessage(context.Background(), sessionKey, "user", "hello"))
	require.NoError(t, store.Close())

	jsonlInfo, err := os.Stat(store.jsonlPath(sessionKey))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), jsonlInfo.Mode().Perm())

	metaInfo, err := os.Stat(store.metaPath(sessionKey))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), metaInfo.Mode().Perm())

	// Also verify rewriteJSONL preserves 0600 permissions.
	store2, err := NewJSONLStore(dir)
	require.NoError(t, err)
	require.NoError(t, store2.rewriteJSONL(sessionKey, []providers.Message{
		{Role: "user", Content: "rewritten"},
	}))
	require.NoError(t, store2.Close())

	jsonlInfoAfter, err := os.Stat(store2.jsonlPath(sessionKey))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), jsonlInfoAfter.Mode().Perm())
}

func TestJSONLStore_ConcurrentAddMessageAndClose(t *testing.T) {
	const (
		iterations = 20
		writers    = 8
		perWriter  = 25
	)

	for iter := 0; iter < iterations; iter++ {
		dir := filepath.Join(t.TempDir(), fmt.Sprintf("race-%d", iter))
		store, err := NewJSONLStore(dir)
		require.NoError(t, err)

		const sessionKey = "race-session"
		var (
			wg       sync.WaitGroup
			startCh  = make(chan struct{})
			expected = writers * perWriter
		)

		for w := 0; w < writers; w++ {
			wg.Add(1)
			go func(writerID int) {
				defer wg.Done()
				<-startCh
				for i := 0; i < perWriter; i++ {
					content := fmt.Sprintf("w%d-m%d", writerID, i)
					assert.NoError(t, store.AddMessage(context.Background(), sessionKey, "user", content))
				}
			}(w)
		}

		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startCh
			assert.NoError(t, store.Close())
		}()

		close(startCh)
		wg.Wait()

		// Reopen store to verify every accepted message is durable on disk.
		verifyStore, err := NewJSONLStore(dir)
		require.NoError(t, err)
		history, err := verifyStore.GetHistory(context.Background(), sessionKey)
		require.NoError(t, err)
		require.NoError(t, verifyStore.Close())

		assert.Len(t, history, expected, "iteration %d lost messages during concurrent Close", iter)
	}
}
