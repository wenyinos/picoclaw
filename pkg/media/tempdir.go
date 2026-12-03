package media

import (
	"os"
	"path/filepath"
)

const (
	TempDirName      = "picoclaw_media"
	WorkspaceDirName = "media"
)

// TempDir returns the shared temporary directory used for downloaded media.
func TempDir() string {
	return filepath.Join(os.TempDir(), TempDirName)
}

// WorkspaceMediaDir returns the persistent media/cache directory inside a
// workspace. TTS output lives here instead of the process temp directory.
func WorkspaceMediaDir(workspace string) string {
	return filepath.Join(workspace, WorkspaceDirName)
}
