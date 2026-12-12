//go:build goolm

package matrix

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/crypto"
	"maunium.net/go/mautrix/crypto/cryptohelper"
	"maunium.net/go/mautrix/crypto/goolm/account"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"github.com/sipeed/picoclaw/pkg/logger"
)

func init() {
	gob.Register(&account.Account{})
}

// cryptoSnapshot is the persistent subset of crypto.MemoryStore. The
// OlmHashes set is deliberately omitted because it contains only an
// anti-replay cache; losing it after a restart is safe.
type cryptoSnapshot struct {
	Account               *crypto.OlmAccount
	Sessions              map[id.SenderKey]crypto.OlmSessionList
	GroupSessions         map[id.RoomID]map[id.SessionID]*crypto.InboundGroupSession
	WithheldGroupSessions map[id.RoomID]map[id.SessionID]*event.RoomKeyWithheldEventContent
	OutGroupSessions      map[id.RoomID]*crypto.OutboundGroupSession
	SharedGroupSessions   map[id.UserID]map[id.IdentityKey]map[id.SessionID]struct{}
	Devices               map[id.UserID]map[id.DeviceID]*id.Device
	CrossSigningKeys      map[id.UserID]map[id.CrossSigningUsage]id.CrossSigningKey
	KeySignatures         map[id.UserID]map[id.Ed25519]map[id.UserID]map[id.Ed25519]string
	OutdatedUsers         map[id.UserID]struct{}
	Secrets               map[id.Secret]string
}

type matrixCrypto struct {
	client *mautrix.Client
	helper *cryptohelper.CryptoHelper
	store  *crypto.MemoryStore
	path   string

	saveMu sync.Mutex
	cancel context.CancelFunc
}

func (c *MatrixChannel) startE2EE(ctx context.Context, mode string) error {
	if c.accessToken == "" {
		return fmt.Errorf("matrix: e2ee requires an access token")
	}
	if c.workspace == "" {
		return fmt.Errorf("matrix: e2ee requires a workspace path")
	}
	dbPath := strings.TrimSpace(c.cfg.CryptoDatabasePath)
	if dbPath == "" {
		dbPath = filepath.Join(c.workspace, "matrix-crypto.gob")
	} else if !filepath.IsAbs(dbPath) {
		dbPath = filepath.Join(c.workspace, dbPath)
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return fmt.Errorf("matrix: create crypto directory: %w", err)
	}

	passphrase := c.cfg.CryptoPassphrase
	if strings.TrimSpace(passphrase) == "" {
		sum := sha256.Sum256([]byte("picoclaw-matrix-" + c.accessToken))
		passphrase = hex.EncodeToString(sum[:])
		logger.WarnCF(componentName, "Matrix crypto_passphrase is empty; using a token-derived key", nil)
	}

	client, err := mautrix.NewClient(c.homeserver, id.UserID(c.userID), c.accessToken)
	if err != nil {
		return fmt.Errorf("matrix: e2ee client: %w", err)
	}
	if c.deviceID == "" {
		whoami, err := client.Whoami(ctx)
		if err != nil {
			return fmt.Errorf("matrix: e2ee whoami: %w", err)
		}
		c.deviceID = whoami.DeviceID.String()
	}
	client.DeviceID = id.DeviceID(c.deviceID)
	client.StateStore = mautrix.NewMemoryStateStore()

	var holder *matrixCrypto
	store := crypto.NewMemoryStore(func() error {
		if holder == nil {
			return nil
		}
		return holder.saveSnapshot()
	})
	loadCryptoSnapshot(dbPath, store)

	helper, err := cryptohelper.NewCryptoHelper(client, []byte(passphrase), store)
	if err != nil {
		return fmt.Errorf("matrix: e2ee helper: %w", err)
	}
	e2eeCtx, cancel := context.WithCancel(ctx)
	mc := &matrixCrypto{
		client: client,
		helper: helper,
		store:  store,
		path:   dbPath,
		cancel: cancel,
	}
	// Publish the holder before Init so account creation during Init is
	// persisted immediately.
	holder = mc
	if err := helper.Init(ctx); err != nil {
		holder = nil
		cancel()
		return fmt.Errorf("matrix: e2ee init: %w", err)
	}
	client.Crypto = helper

	syncer, ok := client.Syncer.(mautrix.ExtensibleSyncer)
	if !ok {
		holder = nil
		cancel()
		return fmt.Errorf("matrix: e2ee syncer does not support extension")
	}
	syncer.OnEvent(client.StateStoreSyncHandler)
	syncer.OnEventType(event.EventMessage, func(ctx context.Context, evt *event.Event) {
		c.handleE2EEMessage(ctx, evt)
	})
	syncer.OnEventType(event.StateMember, func(ctx context.Context, evt *event.Event) {
		if !c.cfg.JoinOnInvite || evt.StateKey == nil || *evt.StateKey != c.userID {
			return
		}
		var member event.MemberEventContent
		if err := evt.Content.ParseRaw(event.StateMember); err != nil {
			return
		}
		if member.Membership != event.MembershipInvite {
			return
		}
		if _, err := client.JoinRoom(ctx, evt.RoomID.String(), nil); err != nil {
			logger.WarnCF(componentName, "Failed to join invited encrypted room", map[string]any{
				"room_id": evt.RoomID.String(),
				"error":   err.Error(),
			})
		}
	})

	go func() {
		if err := client.SyncWithContext(e2eeCtx); err != nil && e2eeCtx.Err() == nil {
			logger.WarnCF(componentName, "Matrix E2EE sync stopped", map[string]any{
				"error": err.Error(),
			})
		}
	}()
	logger.InfoCF(componentName, "Matrix E2EE enabled", map[string]any{
		"mode":        mode,
		"device_id":   c.deviceID,
		"crypto_file": dbPath,
	})
	c.e2ee = mc
	return nil
}

func (m *matrixCrypto) saveSnapshot() error {
	m.saveMu.Lock()
	defer m.saveMu.Unlock()
	snapshot := cryptoSnapshot{
		Account:               m.store.Account,
		Sessions:              m.store.Sessions,
		GroupSessions:         m.store.GroupSessions,
		WithheldGroupSessions: m.store.WithheldGroupSessions,
		OutGroupSessions:      m.store.OutGroupSessions,
		SharedGroupSessions:   m.store.SharedGroupSessions,
		Devices:               m.store.Devices,
		CrossSigningKeys:      m.store.CrossSigningKeys,
		KeySignatures:         m.store.KeySignatures,
		OutdatedUsers:         m.store.OutdatedUsers,
		Secrets:               m.store.Secrets,
	}
	tmp, err := os.CreateTemp(filepath.Dir(m.path), ".matrix-crypto-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := gob.NewEncoder(tmp).Encode(snapshot); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, m.path)
}

func loadCryptoSnapshot(path string, store *crypto.MemoryStore) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var snapshot cryptoSnapshot
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&snapshot); err != nil {
		logger.WarnCF(componentName, "Ignoring unreadable Matrix crypto store", map[string]any{
			"path":  path,
			"error": err.Error(),
		})
		return
	}
	store.Account = snapshot.Account
	store.Sessions = snapshot.Sessions
	store.GroupSessions = snapshot.GroupSessions
	store.WithheldGroupSessions = snapshot.WithheldGroupSessions
	store.OutGroupSessions = snapshot.OutGroupSessions
	store.SharedGroupSessions = snapshot.SharedGroupSessions
	store.Devices = snapshot.Devices
	store.CrossSigningKeys = snapshot.CrossSigningKeys
	store.KeySignatures = snapshot.KeySignatures
	store.OutdatedUsers = snapshot.OutdatedUsers
	store.Secrets = snapshot.Secrets
}

func (m *matrixCrypto) Decrypt(ctx context.Context, roomID string, eventIn matrixEvent) (matrixEvent, bool) {
	evt := &event.Event{
		Type:    event.NewEventType(eventIn.Type),
		RoomID:  id.RoomID(roomID),
		ID:      id.EventID(eventIn.EventID),
		Sender:  id.UserID(eventIn.Sender),
		Content: event.Content{VeryRaw: eventIn.Content},
	}
	decrypted, err := m.helper.Decrypt(ctx, evt)
	if err != nil || decrypted == nil {
		logger.DebugCF(componentName, "Matrix decrypt failed", map[string]any{
			"event_id": eventIn.EventID,
			"error":    errString(err),
		})
		return matrixEvent{}, false
	}
	content := decrypted.Content.VeryRaw
	if len(content) == 0 {
		encoded, marshalErr := json.Marshal(decrypted.Content)
		if marshalErr != nil {
			return matrixEvent{}, false
		}
		content = encoded
	}
	return matrixEvent{
		Type:    decrypted.Type.Type,
		EventID: decrypted.ID.String(),
		Sender:  decrypted.Sender.String(),
		Content: content,
	}, true
}

func (m *matrixCrypto) Encrypt(ctx context.Context, roomID string, content any) (any, bool, error) {
	stateStore, ok := m.client.StateStore.(crypto.StateStore)
	if !ok {
		return nil, false, fmt.Errorf("matrix: crypto state store unavailable")
	}
	encryptedRoom, err := stateStore.IsEncrypted(ctx, id.RoomID(roomID))
	if err != nil {
		return nil, false, err
	}
	if !encryptedRoom {
		return nil, false, nil
	}
	encrypted, err := m.helper.Encrypt(ctx, id.RoomID(roomID), event.EventMessage, content)
	if err != nil {
		return nil, false, err
	}
	return encrypted, true, nil
}

// handleE2EEMessage converts a decrypted mautrix event into the channel's
// inbound path. The crypto client owns the sync loop in E2EE mode, so the
// plaintext sync loop is disabled to avoid two consumers racing on the same
// device's to-device key queue.
func (c *MatrixChannel) handleE2EEMessage(ctx context.Context, evt *event.Event) {
	if evt == nil || evt.Sender.String() == c.userID {
		return
	}
	content := evt.Content.VeryRaw
	if len(content) == 0 {
		encoded, err := json.Marshal(evt.Content)
		if err != nil {
			return
		}
		content = encoded
	}
	var msg messageContent
	if err := json.Unmarshal(content, &msg); err != nil || (msg.MsgType != "m.text" && msg.MsgType != "m.notice") {
		logger.WarnCF(componentName, "Skipping encrypted non-text event; encrypted media is not supported", map[string]any{
			"room_id":  evt.RoomID.String(),
			"event_id": evt.ID.String(),
			"msgtype":  msg.MsgType,
		})
		return
	}
	c.handleRoomEvent(ctx, evt.RoomID.String(), matrixEvent{
		Type:    evt.Type.Type,
		EventID: evt.ID.String(),
		Sender:  evt.Sender.String(),
		Content: content,
	})
}

func (m *matrixCrypto) Close() error {
	if m == nil {
		return nil
	}
	if m.cancel != nil {
		m.cancel()
	}
	if m.helper != nil {
		_ = m.helper.Close()
	}
	return nil
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
