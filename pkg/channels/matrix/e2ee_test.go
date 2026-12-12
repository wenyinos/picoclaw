//go:build goolm

package matrix

import (
	"context"
	"path/filepath"
	"testing"

	"maunium.net/go/mautrix/crypto"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestCryptoSnapshotRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "matrix-crypto.gob")
	store := crypto.NewMemoryStore(nil)
	store.PutAccount(context.Background(), crypto.NewOlmAccount())
	mc := &matrixCrypto{store: store, path: path}
	if err := mc.saveSnapshot(); err != nil {
		t.Fatalf("saveSnapshot: %v", err)
	}

	loaded := crypto.NewMemoryStore(nil)
	loadCryptoSnapshot(path, loaded)
	if loaded.Account == nil {
		t.Fatal("loaded account is nil")
	}
	if loaded.Account.IdentityKey() != store.Account.IdentityKey() {
		t.Fatal("identity key changed after round trip")
	}
}

func TestContentMsgType(t *testing.T) {
	if got, ok := contentMsgType(map[string]any{"msgtype": "m.text"}); !ok || got != "m.text" {
		t.Fatalf("map msgtype = %q/%v", got, ok)
	}
	if _, ok := contentMsgType(map[string]any{"body": "x"}); ok {
		t.Fatal("missing msgtype should not be detected")
	}
	if got, ok := contentMsgType(struct {
		MsgType string `json:"msgtype"`
	}{MsgType: "m.notice"}); !ok || got != "m.notice" {
		t.Fatalf("struct msgtype = %q/%v", got, ok)
	}
}

func TestStartE2EERequiresWorkspace(t *testing.T) {
	bc := &config.Channel{Type: config.ChannelMatrix}
	settings := &config.MatrixSettings{
		Homeserver:  "https://matrix.example",
		UserID:      "@bot:example",
		AccessToken: *config.NewSecureString("token"),
		E2EEMode:    "required",
	}
	ch, err := NewMatrixChannel(bc, settings, nil)
	if err != nil {
		t.Fatalf("NewMatrixChannel: %v", err)
	}
	if err := ch.startE2EE(context.Background(), "required"); err == nil {
		t.Fatal("startE2EE should reject a missing workspace")
	}
}
