package matrix

import (
	"encoding/json"
	"fmt"
	"os"

	"maunium.net/go/mautrix/crypto/attachment"
	"maunium.net/go/mautrix/event"
)

// encryptMediaFile encrypts a local file for a Matrix encrypted room. The
// returned ciphertext has the same length as the plaintext; the file metadata
// carries the key, IV and SHA-256 digest required by the Matrix spec.
func encryptMediaFile(localPath string) ([]byte, *event.EncryptedFileInfo, int64, error) {
	plaintext, err := os.ReadFile(localPath)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("matrix: read media: %w", err)
	}
	size := int64(len(plaintext))
	file := attachment.NewEncryptedFile()
	file.EncryptInPlace(plaintext)
	return plaintext, &event.EncryptedFileInfo{EncryptedFile: *file}, size, nil
}

// decryptMediaData verifies and decrypts one Matrix encrypted attachment.
func decryptMediaData(ciphertext []byte, file *event.EncryptedFileInfo) ([]byte, error) {
	plaintext, err := file.DecryptInPlaceReturn(ciphertext)
	if err != nil {
		return nil, fmt.Errorf("matrix: decrypt media: %w", err)
	}
	return plaintext, nil
}

// contentHasEncryptedFile reports whether media content carries the `file`
// object instead of a plaintext `url`. It is used as a fail-closed guard
// before encrypting an event for an encrypted room.
func contentHasEncryptedFile(content any) bool {
	raw, err := json.Marshal(content)
	if err != nil {
		return false
	}
	var probe struct {
		File json.RawMessage `json:"file"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return false
	}
	return len(probe.File) > 0 && string(probe.File) != "null"
}
