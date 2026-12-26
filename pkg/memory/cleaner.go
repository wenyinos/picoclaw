package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/providers"
)

// LocatorCleaner removes messages from JSONL sessions when their content
// exactly matches the versioned HMAC recorded at forget time. It never
// guesses: a message whose digest does not match is reported as unavailable,
// not deleted.
//
// The digest function must be the forget ledger's Digest, so the comparison
// uses the same key and normalization the locator was created with.
type LocatorCleaner struct {
	store     Store
	digest    func(string) string
	keyDigest func(keyID, text string) (string, bool)
}

// NewLocatorCleaner builds a cleaner over a session store.
func NewLocatorCleaner(store Store, digest func(string) string) *LocatorCleaner {
	return &LocatorCleaner{store: store, digest: digest}
}

// SetKeyDigestFunc enables multi-key HMAC resolution for rotated ledger keys.
// When a locator carries a KeyID, unknown keys are rejected without falling
// back to the active digest function.
func (c *LocatorCleaner) SetKeyDigestFunc(fn func(keyID, text string) (string, bool)) {
	if c == nil {
		return
	}
	c.keyDigest = fn
}

// CleanLocators implements memstore.MessageCleaner.
func (c *LocatorCleaner) CleanLocators(
	ctx context.Context,
	locators []memstore.SourceLocator,
) (memstore.CleanupOutcome, error) {
	out := memstore.CleanupOutcome{}
	if c == nil || c.store == nil || (c.digest == nil && c.keyDigest == nil) {
		return out, fmt.Errorf("memory: cleaner is not configured")
	}
	mutator, ok := c.store.(HistoryMutator)
	if !ok {
		out.Unavailable = len(locators)
		out.Details = append(out.Details,
			"session backend does not provide an atomic history mutation")
		return out, nil
	}

	// Group by session so each file is read, verified and rewritten once.
	bySession := map[string][]memstore.SourceLocator{}
	for _, loc := range locators {
		if strings.HasPrefix(loc.RootType, "seahorse.") {
			continue // another backend owns this locator
		}
		if loc.SessionKey == "" || loc.EvidenceHMAC == "" {
			out.Unavailable++
			out.Details = append(out.Details,
				fmt.Sprintf("session %q: no exact content locator", loc.SessionKey))
			out.Receipts = append(out.Receipts, memstore.LocatorReceipt{
				Backend: "jsonl", LocatorKey: memstore.LocatorReceiptKey(loc),
				State: memstore.ReceiptUnavailable, ReasonCode: "locator_incomplete",
			})
			continue
		}
		bySession[loc.SessionKey] = append(bySession[loc.SessionKey], loc)
	}

	owner, hasOwnership := c.store.(memstore.SessionOwnership)
	for sessionKey, locs := range bySession {
		if hasOwnership && !owner.OwnsSession(sessionKey) {
			// Another agent's JSONL store owns this session. Leaving the receipt
			// absent lets the composite decide whether any backend covered it.
			continue
		}
		idx := buildLocatorIndex(locs)
		matched := make([]bool, len(locs))
		removed := 0
		err := mutator.MutateHistory(ctx, sessionKey, func(history []providers.Message) ([]providers.Message, error) {
			keep := make([]providers.Message, 0, len(history))
			for _, msg := range history {
				if c.matchMessage(msg, idx, matched) {
					removed++
					continue
				}
				keep = append(keep, msg)
			}
			return keep, nil
		})
		if err != nil {
			out.Unavailable += len(locs)
			out.Details = append(out.Details,
				fmt.Sprintf("session %q: atomic rewrite failed: %v", sessionKey, err))
			for _, loc := range locs {
				out.Receipts = append(out.Receipts, memstore.LocatorReceipt{
					Backend: "jsonl", LocatorKey: memstore.LocatorReceiptKey(loc),
					State: memstore.ReceiptUnavailable, ReasonCode: "atomic_rewrite_failed",
				})
			}
			continue
		}
		for i, loc := range locs {
			if !matched[i] {
				out.Unavailable++
				out.Details = append(out.Details,
					fmt.Sprintf("session %q: root %s no longer matches (unverifiable)",
						sessionKey, rootLabel(loc)))
				out.Receipts = append(out.Receipts, memstore.LocatorReceipt{
					Backend: "jsonl", LocatorKey: memstore.LocatorReceiptKey(loc),
					State: memstore.ReceiptUnavailable, ReasonCode: "root_no_match",
				})
				continue
			}
			out.Receipts = append(out.Receipts, memstore.LocatorReceipt{
				Backend: "jsonl", LocatorKey: memstore.LocatorReceiptKey(loc),
				State: memstore.ReceiptRemoved, ReasonCode: "exact_root_match", Removed: 1,
			})
		}
		if removed > 0 {
			out.Removed += removed
			out.Sessions++
		}
	}
	return out, nil
}

func rootLabel(loc memstore.SourceLocator) string {
	if loc.RootType != "" {
		return loc.RootType
	}
	return "legacy-content"
}

type keyedDigestBucket struct {
	keyID  string
	byHash map[string][]int
}

type locatorFieldIndex struct {
	defaultMap map[string][]int
	byKey      map[string]*keyedDigestBucket
}

func (f *locatorFieldIndex) empty() bool {
	return len(f.defaultMap) == 0 && len(f.byKey) == 0
}

func (f *locatorFieldIndex) add(keyID, want string, pos int) {
	if keyID != "" {
		if f.byKey == nil {
			f.byKey = make(map[string]*keyedDigestBucket)
		}
		bucket := f.byKey[keyID]
		if bucket == nil {
			bucket = &keyedDigestBucket{
				keyID:  keyID,
				byHash: make(map[string][]int),
			}
			f.byKey[keyID] = bucket
		}
		bucket.byHash[want] = append(bucket.byHash[want], pos)
		return
	}
	if f.defaultMap == nil {
		f.defaultMap = make(map[string][]int)
	}
	f.defaultMap[want] = append(f.defaultMap[want], pos)
}

type locatorIndex struct {
	content   locatorFieldIndex
	reasoning locatorFieldIndex
	toolArgs  locatorFieldIndex
	toolText  locatorFieldIndex
}

func buildLocatorIndex(locs []memstore.SourceLocator) locatorIndex {
	var idx locatorIndex
	for i, loc := range locs {
		want := loc.EvidenceHMAC
		if want == "" {
			continue
		}
		keyID := strings.TrimSpace(loc.KeyID)
		switch loc.RootType {
		case "jsonl.reasoning":
			idx.reasoning.add(keyID, want, i)
		case "jsonl.tool_args":
			idx.toolArgs.add(keyID, want, i)
		case "jsonl.tool_text":
			idx.toolText.add(keyID, want, i)
		case "jsonl.tool_result":
			idx.content.add(keyID, want, i)
		default:
			// Legacy locators were built from the whole evidence text. Match
			// complete message fields; never compare a fragment with a longer field.
			idx.content.add(keyID, want, i)
			idx.reasoning.add(keyID, want, i)
			idx.toolArgs.add(keyID, want, i)
		}
	}
	return idx
}

func markMatched(table map[string][]int, digest string, matched []bool) bool {
	indices, ok := table[digest]
	if !ok {
		return false
	}
	for _, i := range indices {
		matched[i] = true
	}
	return true
}

func (c *LocatorCleaner) matchField(field locatorFieldIndex, text string, matched []bool) bool {
	if field.empty() || text == "" {
		return false
	}
	remove := false
	if len(field.defaultMap) > 0 && c.digest != nil {
		if markMatched(field.defaultMap, c.digest(text), matched) {
			remove = true
		}
	}
	for keyID, bucket := range field.byKey {
		var (
			digest string
			ok     bool
		)
		if c.keyDigest != nil {
			digest, ok = c.keyDigest(keyID, text)
		} else if c.digest != nil {
			digest, ok = c.digest(text), true
		}
		if !ok {
			continue
		}
		if markMatched(bucket.byHash, digest, matched) {
			remove = true
		}
	}
	return remove
}

func (c *LocatorCleaner) matchMessage(msg providers.Message, idx locatorIndex, matched []bool) bool {
	remove := false
	if c.matchField(idx.content, msg.Content, matched) {
		remove = true
	}
	if c.matchField(idx.reasoning, msg.ReasoningContent, matched) {
		remove = true
	}
	if (!idx.toolArgs.empty() || !idx.toolText.empty()) && len(msg.ToolCalls) > 0 {
		for _, call := range msg.ToolCalls {
			if call.Function == nil || call.Function.Arguments == "" {
				continue
			}
			if c.matchField(idx.toolArgs, call.Function.Arguments, matched) {
				remove = true
			}
			if !idx.toolText.empty() {
				var args map[string]any
				if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
					continue
				}
				for _, value := range args {
					if text, ok := value.(string); ok && text != "" {
						if c.matchField(idx.toolText, text, matched) {
							remove = true
						}
					}
				}
			}
		}
	}
	return remove
}
