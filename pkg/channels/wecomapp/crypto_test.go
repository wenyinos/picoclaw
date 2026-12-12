package wecomapp

import (
	"bytes"
	"testing"
)

// WeCom's public callback documentation sample.
const (
	knownToken     = "QDG6eK"
	knownAESKey    = "jWmYm7qr5nMoAUwZRjGtBxmz3KA1tkAj3ykkR6q2B2C"
	knownCorpID    = "wx5823bf96d3bd56c7"
	knownTimestamp = "1409659589"
	knownNonce     = "263014780"
	knownEchoStr   = "P9nAzCzyDtyTWESHep1vC5X9xho/qYX3Zpb4yKa9SKld1DsH3Iyt3tP3zNdtp+4RPcs8TgAE7OaBO+FZXvnaqQ=="
	knownSignature = "5c45ff5e21c57e6ad56bac8758b79b1d9ac89fd3"
)

func TestComputeWeComSignatureKnownVector(t *testing.T) {
	got := computeWeComSignature(knownToken, knownTimestamp, knownNonce, knownEchoStr)
	if got != knownSignature {
		t.Fatalf("signature = %q, want %q", got, knownSignature)
	}
}

func TestDecryptWeComMessageKnownVector(t *testing.T) {
	key, err := decodeEncodingAESKey(knownAESKey)
	if err != nil {
		t.Fatalf("decode key: %v", err)
	}
	msg, corpID, err := decryptWeComMessage(key, knownEchoStr)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if corpID != knownCorpID {
		t.Fatalf("corpID = %q, want %q", corpID, knownCorpID)
	}
	if len(msg) == 0 {
		t.Fatal("decrypted message is empty")
	}
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	key, err := decodeEncodingAESKey(knownAESKey)
	if err != nil {
		t.Fatalf("decode key: %v", err)
	}
	msg := []byte("hello wecom app")
	random := bytes.Repeat([]byte{0x42}, 16)

	encrypted, err := encryptWeComMessage(key, msg, knownCorpID, random)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	gotMsg, gotCorpID, err := decryptWeComMessage(key, encrypted)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if !bytes.Equal(gotMsg, msg) {
		t.Fatalf("msg = %q, want %q", gotMsg, msg)
	}
	if gotCorpID != knownCorpID {
		t.Fatalf("corpID = %q, want %q", gotCorpID, knownCorpID)
	}
}

func TestEncryptWeComMessageRandomLength(t *testing.T) {
	key, err := decodeEncodingAESKey(knownAESKey)
	if err != nil {
		t.Fatalf("decode key: %v", err)
	}
	if _, err := encryptWeComMessage(key, []byte("x"), knownCorpID, []byte("short")); err == nil {
		t.Fatal("expected error for non-16-byte random prefix")
	}
}

func TestDecodeEncodingAESKeyRejectsBadKey(t *testing.T) {
	if _, err := decodeEncodingAESKey("not-base64!!!"); err == nil {
		t.Fatal("expected error for invalid base64")
	}
	if _, err := decodeEncodingAESKey("c2hvcnQ="); err == nil {
		t.Fatal("expected error for wrong key length")
	}
}
