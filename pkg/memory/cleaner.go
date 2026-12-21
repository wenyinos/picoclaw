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
	store  Store
	digest func(string) string
}

// NewLocatorCleaner builds a cleaner over a session store.
func NewLocatorCleaner(store Store, digest func(string) string) *LocatorCleaner {
	return &LocatorCleaner{store: store, digest: digest}
}

// CleanLocators implements memstore.MessageCleaner.
func (c *LocatorCleaner) CleanLocators(
	ctx context.Context,
	locators []memstore.SourceLocator,
) (memstore.CleanupOutcome, error) {
	out := memstore.CleanupOutcome{}
	if c == nil || c.store == nil || c.digest == nil {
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

type locatorIndex struct {
	content   map[string][]int
	reasoning map[string][]int
	toolArgs  map[string][]int
	toolText  map[string][]int
}

func buildLocatorIndex(locs []memstore.SourceLocator) locatorIndex {
	var idx locatorIndex
	add := func(m *map[string][]int, want string, pos int) {
		if *m == nil {
			*m = make(map[string][]int)
		}
		(*m)[want] = append((*m)[want], pos)
	}
	for i, loc := range locs {
		want := loc.EvidenceHMAC
		if want == "" {
			continue
		}
		switch loc.RootType {
		case "jsonl.reasoning":
			add(&idx.reasoning, want, i)
		case "jsonl.tool_args":
			add(&idx.toolArgs, want, i)
		case "jsonl.tool_text":
			add(&idx.toolText, want, i)
		case "jsonl.tool_result":
			add(&idx.content, want, i)
		default:
			// Legacy locators were built from the whole evidence text. Match
			// complete message fields; never compare a fragment with a longer field.
			add(&idx.content, want, i)
			add(&idx.reasoning, want, i)
			add(&idx.toolArgs, want, i)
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

func (c *LocatorCleaner) matchMessage(msg providers.Message, idx locatorIndex, matched []bool) bool {
	remove := false
	if len(idx.content) > 0 && msg.Content != "" {
		if markMatched(idx.content, c.digest(msg.Content), matched) {
			remove = true
		}
	}
	if len(idx.reasoning) > 0 && msg.ReasoningContent != "" {
		if markMatched(idx.reasoning, c.digest(msg.ReasoningContent), matched) {
			remove = true
		}
	}
	if (len(idx.toolArgs) > 0 || len(idx.toolText) > 0) && len(msg.ToolCalls) > 0 {
		for _, call := range msg.ToolCalls {
			if call.Function == nil || call.Function.Arguments == "" {
				continue
			}
			if len(idx.toolArgs) > 0 {
				if markMatched(idx.toolArgs, c.digest(call.Function.Arguments), matched) {
					remove = true
				}
			}
			if len(idx.toolText) > 0 {
				var args map[string]any
				if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
					continue
				}
				for _, value := range args {
					if text, ok := value.(string); ok && text != "" {
						if markMatched(idx.toolText, c.digest(text), matched) {
							remove = true
						}
					}
				}
			}
		}
	}
	return remove
}
