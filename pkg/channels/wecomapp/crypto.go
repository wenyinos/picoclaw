package wecomapp

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // WeCom protocol mandates SHA-1 signatures.
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// wecomAESKeyBytes is the fixed AES-256 key length derived from EncodingAESKey.
const wecomAESKeyBytes = 32

// wecomPKCS7BlockSize is the PKCS#7 block size used by the WeCom callback
// protocol. It is 32 bytes, not the AES block size (16).
const wecomPKCS7BlockSize = 32

// computeWeComSignature returns the lowercase hex SHA-1 of the sorted
// token/timestamp/nonce/encrypt tuple. WeCom uses this for both the GET
// verification and encrypted POST callbacks.
func computeWeComSignature(token, timestamp, nonce, encrypt string) string {
	parts := []string{token, timestamp, nonce, encrypt}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, ""))) //nolint:gosec // protocol requirement
	return hex.EncodeToString(sum[:])
}

// decodeEncodingAESKey decodes the 43-character base64 EncodingAESKey into the
// 32-byte AES key. WeCom omits the trailing "=" padding.
func decodeEncodingAESKey(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, fmt.Errorf("encoding aes key is empty")
	}
	if len(value)%4 != 0 {
		value += strings.Repeat("=", 4-len(value)%4)
	}
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("decode encoding aes key: %w", err)
	}
	if len(key) != wecomAESKeyBytes {
		return nil, fmt.Errorf("encoding aes key decoded to %d bytes, want %d", len(key), wecomAESKeyBytes)
	}
	return key, nil
}

// decryptWeComMessage decrypts a base64 ciphertext and returns the embedded
// message plus the trailing corp ID.
func decryptWeComMessage(key []byte, encrypted string) ([]byte, string, error) {
	ciphertext, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encrypted))
	if err != nil {
		return nil, "", fmt.Errorf("decode ciphertext: %w", err)
	}
	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return nil, "", fmt.Errorf("ciphertext length %d is not a multiple of %d", len(ciphertext), aes.BlockSize)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, "", fmt.Errorf("create aes cipher: %w", err)
	}
	plaintext := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, key[:aes.BlockSize]).CryptBlocks(plaintext, ciphertext)

	plaintext, err = pkcs7Unpad(plaintext, wecomPKCS7BlockSize)
	if err != nil {
		return nil, "", err
	}
	// Layout: random(16) + msg_len(4, big endian) + msg + corp_id.
	if len(plaintext) < 20 {
		return nil, "", fmt.Errorf("plaintext too short: %d bytes", len(plaintext))
	}
	msgLen := int(binary.BigEndian.Uint32(plaintext[16:20]))
	if msgLen < 0 || 20+msgLen > len(plaintext) {
		return nil, "", fmt.Errorf("invalid message length %d (plaintext %d bytes)", msgLen, len(plaintext))
	}
	msg := plaintext[20 : 20+msgLen]
	corpID := string(plaintext[20+msgLen:])
	return msg, corpID, nil
}

// encryptWeComMessage builds a WeCom callback payload. random must be exactly
// 16 bytes; pass nil to generate it with crypto/rand.
func encryptWeComMessage(key []byte, msg []byte, corpID string, random []byte) (string, error) {
	if len(random) == 0 {
		random = make([]byte, 16)
		if _, err := rand.Read(random); err != nil {
			return "", fmt.Errorf("generate random prefix: %w", err)
		}
	}
	if len(random) != 16 {
		return "", fmt.Errorf("random prefix must be 16 bytes, got %d", len(random))
	}

	plaintext := make([]byte, 0, 16+4+len(msg)+len(corpID))
	plaintext = append(plaintext, random...)
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(msg)))
	plaintext = append(plaintext, length[:]...)
	plaintext = append(plaintext, msg...)
	plaintext = append(plaintext, corpID...)

	plaintext = pkcs7Pad(plaintext, wecomPKCS7BlockSize)

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("create aes cipher: %w", err)
	}
	ciphertext := make([]byte, len(plaintext))
	cipher.NewCBCEncrypter(block, key[:aes.BlockSize]).CryptBlocks(ciphertext, plaintext)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	padding := blockSize - len(data)%blockSize
	return append(data, bytesRepeat(byte(padding), padding)...)
}

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 || len(data)%blockSize != 0 {
		return nil, fmt.Errorf("invalid padded length %d", len(data))
	}
	padding := int(data[len(data)-1])
	if padding == 0 || padding > blockSize {
		return nil, fmt.Errorf("invalid padding size %d", padding)
	}
	for i := 0; i < padding; i++ {
		if data[len(data)-1-i] != byte(padding) {
			return nil, fmt.Errorf("invalid padding byte")
		}
	}
	return data[:len(data)-padding], nil
}

func bytesRepeat(b byte, count int) []byte {
	out := make([]byte, count)
	for i := range out {
		out[i] = b
	}
	return out
}
