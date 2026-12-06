package memstore

import (
	"context"
	"testing"
)

func TestPersonaDomainIsolationAndLegacyFallback(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Global default (pre-routing configuration).
	if _, err := s.UpsertPersonaScoped(ctx, "legacy", "旧人设", "全局语气", true, RealmReal, "private", "user"); err != nil {
		t.Fatalf("legacy persona: %v", err)
	}
	if _, err := s.UpsertPersonaScopedDomain(ctx, "lover", "恋人", "恋人语气", true, RealmReal, "private", "user", "dom_lover"); err != nil {
		t.Fatalf("lover persona: %v", err)
	}
	if _, err := s.UpsertPersonaScopedDomain(ctx, "friend", "朋友", "朋友语气", true, RealmReal, "private", "user", "dom_friends"); err != nil {
		t.Fatalf("friend persona: %v", err)
	}

	got, err := s.GetActivePersonaForChatDomain(ctx, "dom_lover", "pico", "private", nil, false)
	if err != nil || got == nil || got.ID != "lover" {
		t.Fatalf("lover domain persona = %+v, %v", got, err)
	}
	got, err = s.GetActivePersonaForChatDomain(ctx, "dom_friends", "pico", "private", nil, false)
	if err != nil || got == nil || got.ID != "friend" {
		t.Fatalf("friends domain persona = %+v, %v", got, err)
	}
	// A routed domain without its own persona falls back to the legacy default.
	got, err = s.GetActivePersonaForChatDomain(ctx, "dom_other", "pico", "private", nil, false)
	if err != nil || got == nil || got.ID != "legacy" {
		t.Fatalf("fallback persona = %+v, %v", got, err)
	}

	// Activating a new lover version must not deactivate the friends persona.
	if _, err := s.UpsertPersonaScopedDomain(ctx, "lover", "恋人2", "新恋人语气", true, RealmReal, "private", "user", "dom_lover"); err != nil {
		t.Fatalf("second lover version: %v", err)
	}
	got, err = s.GetActivePersonaForChatDomain(ctx, "dom_friends", "pico", "private", nil, false)
	if err != nil || got == nil || got.ID != "friend" {
		t.Fatalf("friends persona was deactivated by lover activation: %+v, %v", got, err)
	}
}

func TestPersonaDomainColumnMigration(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if !s.hasColumnLocked(ctx, "personas", "domain_id") {
		t.Fatal("fresh database must have personas.domain_id")
	}
	// Simulate a database created before the persona domain column existed.
	for _, stmt := range []string{
		`DROP INDEX IF EXISTS ix_personas_domain`,
		`ALTER TABLE personas DROP COLUMN domain_id`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("simulate legacy db (%s): %v", stmt, err)
		}
	}
	path := s.path
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if !reopened.PendingMigration() {
		t.Fatal("missing personas.domain_id must require an explicit migration")
	}
	if _, err := reopened.ApplyMigration(ctx); err != nil {
		t.Fatalf("ApplyMigration: %v", err)
	}
	if reopened.PendingMigration() {
		t.Fatal("still pending after migration")
	}
	var count int
	if err := reopened.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pragma_table_info('personas') WHERE name='domain_id'`).Scan(&count); err != nil {
		t.Fatalf("check column: %v", err)
	}
	if count != 1 {
		t.Fatalf("personas.domain_id count = %d, want 1", count)
	}
	// Idempotent second run.
	if _, err := reopened.ApplyMigration(ctx); err != nil {
		t.Fatalf("second ApplyMigration: %v", err)
	}
}
