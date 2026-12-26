package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sipeed/picoclaw/cmd/picoclaw/internal"
	"github.com/sipeed/picoclaw/pkg/agent"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/evolution"
	sessionmem "github.com/sipeed/picoclaw/pkg/memory"
	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/pid"
	"github.com/sipeed/picoclaw/pkg/seahorse"
	"github.com/sipeed/picoclaw/pkg/statebackup"
)

type cliCleanerGroup []memstore.MessageCleaner

func (g cliCleanerGroup) CleanLocators(
	ctx context.Context,
	locators []memstore.SourceLocator,
) (memstore.CleanupOutcome, error) {
	total := memstore.CleanupOutcome{}
	for _, cleaner := range g {
		outcome, err := cleaner.CleanLocators(ctx, locators)
		if err != nil {
			total.Unavailable += len(locators)
			total.Details = append(total.Details, err.Error())
			continue
		}
		total.Removed += outcome.Removed
		total.AlreadyAbsent += outcome.AlreadyAbsent
		total.Unavailable += outcome.Unavailable
		total.OutcomeUnknown += outcome.OutcomeUnknown
		total.Sessions += outcome.Sessions
		total.Details = append(total.Details, outcome.Details...)
		total.Receipts = append(total.Receipts, outcome.Receipts...)
	}
	return total, nil
}

// NewMemoryCommand returns the `picoclaw memory` command group.
func NewMemoryCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "memory",
		Short: "Manage long-term memory (SQLite)",
	}
	cmd.AddCommand(
		newBackupCommand(),
		newListBackupsCommand(),
		newRestoreCommand(),
		newCancelRestoreCommand(),
		newMigrateCommand(),
		newRepairCommand(),
		newInspectCommand(),
		newRebuildFTSCommand(),
		newForgetCommand(),
		newForgetAuditCommand(),
		newReplayForgetCommand(),
		newCleanupCommand(),
		newRequeueJobCommand(),
		newRecoveryStatusCommand(),
		newLedgerVerifyCommand(),
		newRotateLedgerKeyCommand(),
		newCapsuleCommand(),
		newImportCommand(),
		newAuditCommand(),
		newStatsCommand(),
		newCompactCommand(),
		newExportCommand(),
		newRenderCommand(),
		newTimelineCommand(),
		newSuggestClustersCommand(),
		newBackfillEmbeddingsCommand(),
		newSearchCommand(),
	)
	return cmd
}

func newBackupCommand() *cobra.Command {
	var full bool
	cmd := &cobra.Command{
		Use:   "backup",
		Short: "Create a memory backup, or a full installation archive with --full",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := internal.LoadConfig()
			if err != nil {
				return err
			}
			if full {
				info, err := statebackup.CreateFullBackup(context.Background(), statebackup.BackupOptions{
					Home:         config.GetHome(),
					ConfigPath:   internal.GetConfigPath(),
					Workspace:    cfg.Agents.Defaults.Workspace,
					MemoryDBPath: cfg.Memory.DBPath,
					Retention:    cfg.Memory.EffectiveBackupRetention(),
				})
				if err != nil {
					return err
				}
				return encodeJSON(cmd, info)
			}
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			info, err := store.CreateBackup(context.Background())
			if err != nil {
				return err
			}
			return encodeJSON(cmd, info)
		},
	}
	cmd.Flags().BoolVar(&full, "full", false, "archive config, secrets, workspace and SQLite snapshots")
	return cmd
}

func newListBackupsCommand() *cobra.Command {
	var full bool
	cmd := &cobra.Command{
		Use:   "list-backups",
		Short: "List memory backups, or full installation archives with --full",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if full {
				backups, err := statebackup.ListFullBackups(config.GetHome())
				if err != nil {
					return err
				}
				return encodeJSON(cmd, backups)
			}
			cfg, err := internal.LoadConfig()
			if err != nil {
				return err
			}
			backups, err := memstore.ListBackupsFor(cfg.Agents.Defaults.Workspace, cfg.Memory.DBPath)
			if err != nil {
				return err
			}
			return encodeJSON(cmd, backups)
		},
	}
	cmd.Flags().BoolVar(&full, "full", false, "list full installation archives")
	return cmd
}

func newRestoreCommand() *cobra.Command {
	var archive string
	var full, migrate, yes, apply bool
	cmd := &cobra.Command{
		Use:   "restore",
		Short: "Verify and queue a memory restore; use --full for a full installation archive",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(archive) == "" {
				return fmt.Errorf("--archive is required")
			}
			if filepath.Base(archive) != archive {
				return fmt.Errorf("--archive must be a backup file name, not a path")
			}
			cfg, err := internal.LoadConfig()
			if err != nil {
				if !full {
					return err
				}
				// A full restore is also the recovery path for a broken config.
				cfg = config.DefaultConfig()
				cfg.Agents.Defaults.Workspace = filepath.Join(config.GetHome(), "workspace")
			}
			if full {
				if apply && yes {
					if running := pid.ReadPidFileWithCheck(config.GetHome()); running != nil {
						return fmt.Errorf(
							"gateway is running (PID %d); fully stop PicoClaw before --apply",
							running.PID,
						)
					}
				}
				if !yes {
					manifest, err := statebackup.VerifyArchive(filepath.Join(config.GetHome(), "backups", archive))
					if err != nil {
						return err
					}
					return encodeJSON(cmd, manifest)
				}
				status, err := statebackup.RequestFullRestore(context.Background(), statebackup.BackupOptions{
					Home:         config.GetHome(),
					ConfigPath:   internal.GetConfigPath(),
					Workspace:    cfg.Agents.Defaults.Workspace,
					MemoryDBPath: cfg.Memory.DBPath,
				}, archive, migrate)
				if err != nil {
					return err
				}
				if apply {
					report, applyErr := statebackup.ApplyPendingFullRestore(
						context.Background(), config.GetHome(), internal.GetConfigPath())
					if applyErr != nil {
						return applyErr
					}
					return encodeJSON(cmd, report)
				}
				return encodeJSON(cmd, status)
			}
			if fullStatus, statusErr := statebackup.FullRestoreStatusFor(
				config.GetHome(),
			); statusErr == nil &&
				fullStatus.Pending {
				return fmt.Errorf("a full restore is already queued; cancel it before queueing a memory restore")
			}
			if apply && yes {
				if running := pid.ReadPidFileWithCheck(config.GetHome()); running != nil {
					return fmt.Errorf("gateway is running (PID %d); stop it before --apply", running.PID)
				}
			}
			store, cfg, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			if !yes {
				info, err := store.VerifyBackup(context.Background(), archive, true)
				if err != nil {
					return err
				}
				return encodeJSON(cmd, info)
			}
			status, err := store.RequestRestore(context.Background(), archive, migrate)
			if err != nil {
				return err
			}
			if apply {
				resolved := memstore.ResolveDBPath(cfg.Agents.Defaults.Workspace, cfg.Memory.DBPath)
				_ = store.Close()
				memstore.CloseCachedStore(resolved)
				report, applyErr := memstore.ApplyPendingRestore(
					context.Background(),
					cfg.Agents.Defaults.Workspace,
					cfg.Memory.DBPath,
				)
				if applyErr != nil {
					return applyErr
				}
				return encodeJSON(cmd, report)
			}
			return encodeJSON(cmd, status)
		},
	}
	cmd.Flags().StringVar(&archive, "archive", "", "backup archive name from the backup directory")
	cmd.Flags().BoolVar(&full, "full", false, "restore a full installation archive")
	cmd.Flags().BoolVar(&migrate, "migrate", false, "upgrade a schema v3 memory database while restoring")
	cmd.Flags().BoolVar(&yes, "yes", false, "actually queue the restore; without it this is a verification preview")
	cmd.Flags().BoolVar(&apply, "apply", false, "with --yes, apply immediately after checking the gateway is stopped")
	return cmd
}

func newCancelRestoreCommand() *cobra.Command {
	var full bool
	cmd := &cobra.Command{
		Use:   "cancel-restore",
		Short: "Cancel a queued memory or full restore and delete its staged archive",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if full {
				if err := statebackup.CancelFullRestore(config.GetHome()); err != nil {
					return err
				}
				return encodeJSON(cmd, statebackup.RestoreStatus{})
			}
			cfg, err := internal.LoadConfig()
			if err != nil {
				return err
			}
			status, err := memstore.CancelPendingRestore(cfg.Agents.Defaults.Workspace, cfg.Memory.DBPath)
			if err != nil {
				return err
			}
			return encodeJSON(cmd, status)
		},
	}
	cmd.Flags().BoolVar(&full, "full", false, "cancel a full installation restore")
	return cmd
}

func encodeJSON(cmd *cobra.Command, value any) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}

func newMigrateCommand() *cobra.Command {
	var backup bool
	cmd := &cobra.Command{
		Use:   "migrate",
		Short: "Upgrade memory.db from schema v3 to v4 with a backup",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			if !backup {
				return fmt.Errorf("migration always creates a VACUUM INTO backup; remove --backup=false")
			}
			report, err := store.ApplyMigration(context.Background())
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(report)
		},
	}
	cmd.Flags().BoolVar(&backup, "backup", true, "create a VACUUM INTO backup before migrating")
	return cmd
}

func newRepairCommand() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "repair",
		Short: "Heal missing v4 columns, tables, indexes and the FTS projection",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			if dryRun {
				preview, err := store.RepairPreviewData(context.Background())
				if err != nil {
					return err
				}
				return enc.Encode(preview)
			}
			report, err := store.RepairData(context.Background())
			if err != nil {
				return err
			}
			return enc.Encode(report)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "only preview the repair impact")
	return cmd
}

func newInspectCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "inspect <id>",
		Short: "Show the evidence chain for one memory",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			res, err := store.Inspect(context.Background(), args[0])
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(res)
		},
	}
}

func newRebuildFTSCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "rebuild-fts",
		Short: "Rebuild the full-text index from entries",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			n, err := store.RebuildFTS(context.Background())
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "indexed %d entries\n", n)
			return nil
		},
	}
}

func newForgetCommand() *cobra.Command {
	var yes bool
	var expectedRevision int64
	cmd := &cobra.Command{
		Use:   "forget <id>",
		Short: "Hard-delete a memory and its derived data",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if yes && expectedRevision <= 0 {
				return fmt.Errorf("--yes requires --expected-revision from a fresh preview")
			}
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			preview, err := store.ForgetAtRevision(
				cliAuditContext(store), args[0], !yes, expectedRevision)
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(preview)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "actually delete; without it this is a dry run")
	cmd.Flags().Int64Var(&expectedRevision, "expected-revision", 0, "entry revision from the deletion preview")
	return cmd
}

func newForgetAuditCommand() *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:   "forget-audit",
		Short: "Report historical forget operations without deleting data",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			report, err := store.AuditHistoricalForgets(context.Background(), limit)
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(report)
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 1000, "maximum historical operations to report (1-5000)")
	return cmd
}

func newReplayForgetCommand() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "replay-forget",
		Short: "Re-apply eligible forget tombstones after restoring a backup",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			if !yes {
				preview, err := store.PreviewForgetReplay(context.Background())
				if err != nil {
					return err
				}
				return enc.Encode(preview)
			}
			result, err := store.ExecuteForgetReplay(cliAuditContext(store))
			if err != nil {
				return err
			}
			if err := enc.Encode(result); err != nil {
				return err
			}
			if result.Blocked > 0 || result.Unapproved > 0 || result.Unsupported > 0 {
				return fmt.Errorf(
					"replay incomplete: blocked=%d unapproved=%d unsupported=%d",
					result.Blocked, result.Unapproved, result.Unsupported)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "execute eligible Replay; without it this is a dry run")
	return cmd
}

func newCapsuleCommand() *cobra.Command {
	var preset string
	var domainID string
	cmd := &cobra.Command{
		Use:   "capsule",
		Short: "Print a scene capsule and its token count",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, cfg, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			if strings.TrimSpace(domainID) == "" {
				domainID = memstore.DomainLegacyUnassigned
			}
			var clusterID string
			switch strings.ToLower(strings.TrimSpace(preset)) {
			case "t0", "t0_compact", "":
				if strings.TrimSpace(preset) == "" {
					preset = "t0"
				}
				clusterID = memstore.ResolveCapsulePresetID(domainID, preset)
			default:
				return fmt.Errorf("unknown preset %q (want t0 or t0_compact)", preset)
			}
			capsule, err := store.LoadCapsuleForDomain(context.Background(), clusterID, domainID, "pico",
				memstore.ChatKindPrivate, cfg.Memory.PrivateChannelExclusions, true, cfg.Memory.BudgetTokens)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), capsule.CapsuleText())
			fmt.Fprintf(cmd.OutOrStdout(), "\ntokens=%d items=%d truncated=%v\n",
				capsule.TotalTokens, len(capsule.Items), capsule.Truncated)
			return nil
		},
	}
	cmd.Flags().StringVar(&preset, "preset", "t0", "capsule preset: t0 or t0_compact")
	cmd.Flags().StringVar(&domainID, "domain", memstore.DomainLegacyUnassigned, "memory domain id")
	return cmd
}

func cliAuditContext(store *memstore.Store) context.Context {
	actor := "cli@local"
	if ledger := store.ForgetLedgerRef(); ledger != nil && ledger.UUID() != "" {
		actor = "cli@" + ledger.UUID()
	}
	return memstore.WithAudit(context.Background(), actor, "")
}

func openStore() (*memstore.Store, *config.Config, error) {
	cfg, err := internal.LoadConfig()
	if err != nil {
		return nil, nil, err
	}
	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{
		Enabled:                    cfg.Memory.Enabled,
		DBPath:                     cfg.Memory.DBPath,
		BudgetTokens:               cfg.Memory.BudgetTokens,
		AutoExtract:                cfg.Memory.AutoExtract,
		PrivateChannelExclusions:   cfg.Memory.PrivateChannelExclusions,
		InjectFictional:            cfg.Memory.InjectFictional,
		ReviewRequired:             cfg.Memory.ReviewRequired,
		EpisodicRetentionDays:      cfg.Memory.EpisodicRetentionDays,
		SemanticMinSimilarity:      cfg.Memory.EffectiveSemanticMinSimilarity(),
		RetrievalMinScore:          cfg.Memory.EffectiveRetrievalMinScore(),
		CompanionMoodEnabled:       cfg.Memory.CompanionMoodEnabled,
		CompanionMoodHalfLifeHours: cfg.Memory.EffectiveCompanionMoodHalfLifeHours(),
		RelationshipStageEnabled:   cfg.Memory.RelationshipStageEnabled,
		NarrativeEnabled:           cfg.Memory.NarrativeEnabled,
		BackupRetention:            cfg.Memory.EffectiveBackupRetention(),
		SummaryEnabled:             cfg.Memory.SummaryEnabled,
		AllowToolForwarding:        cfg.Memory.AllowToolForwarding,
	})
	if err != nil {
		return nil, nil, err
	}
	return store, cfg, nil
}

// newCleanupCommand drains queued forget-cleanup jobs into the session JSONL
// backend. It deletes only messages whose content exactly matches the HMAC
// recorded at forget time and reports anything it cannot verify as partial.
func newCleanupCommand() *cobra.Command {
	var maxJobs int
	cmd := &cobra.Command{
		Use:   "cleanup",
		Short: "Drain queued forget-cleanup jobs against JSONL and Seahorse",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if running := pid.ReadPidFileWithCheck(config.GetHome()); running != nil {
				return fmt.Errorf(
					"gateway is running (PID %d); stop it before running offline cleanup",
					running.PID)
			}
			store, cfg, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			ledger := store.ForgetLedgerRef()
			if ledger == nil {
				return fmt.Errorf("forget ledger unavailable; nothing cleaned")
			}
			sessionsDir := filepath.Join(cfg.Agents.Defaults.Workspace, "sessions")
			sessionStore, err := sessionmem.NewJSONLStore(sessionsDir)
			if err != nil {
				return err
			}
			defer sessionStore.Close()
			digest := func(text string) string {
				value, _, _ := ledger.Digest(text)
				return value
			}
			keyDigest := func(keyID, text string) (string, bool) {
				value, _, _, ok := ledger.DigestWithKey(keyID, text)
				return value, ok
			}
			sessionCleaner := sessionmem.NewLocatorCleaner(sessionStore, digest)
			sessionCleaner.SetKeyDigestFunc(keyDigest)
			evolutionCleaner := evolution.NewLocatorCleaner(cfg.Agents.Defaults.Workspace, digest)
			evolutionCleaner.SetKeyDigestFunc(keyDigest)
			cleaners := cliCleanerGroup{
				sessionCleaner,
				evolutionCleaner,
			}
			seahorseEngine, seahorseErr := seahorse.NewEngine(seahorse.Config{
				DBPath: filepath.Join(cfg.Agents.Defaults.Workspace, "sessions", "seahorse.db"),
			}, nil)
			if seahorseErr == nil && seahorseEngine != nil {
				defer seahorseEngine.Close()
				seahorseCleaner := seahorse.NewLocatorCleaner(seahorseEngine, digest)
				seahorseCleaner.SetKeyDigestFunc(keyDigest)
				cleaners = append(cleaners, seahorseCleaner)
			}
			outcome, err := store.RunCleanupJobs(context.Background(), cleaners, maxJobs)
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			if err := enc.Encode(outcome); err != nil {
				return err
			}
			if outcome.Unavailable > 0 || outcome.OutcomeUnknown > 0 || outcome.PersistenceErrors > 0 {
				return fmt.Errorf("cleanup incomplete: unavailable=%d outcome_unknown=%d persistence_errors=%d",
					outcome.Unavailable, outcome.OutcomeUnknown, outcome.PersistenceErrors)
			}
			status, err := store.RecoveryStatus(context.Background())
			if err != nil {
				return err
			}
			stats, err := store.JobStats(context.Background())
			if err != nil {
				return err
			}
			backlog := stats[memstore.JobPending] + stats[memstore.JobRunning]
			if !status.Ready || backlog > 0 {
				return fmt.Errorf(
					"cleanup incomplete: ready=%v blocked_jobs=%d cancelled_jobs=%d blocked_intents=%d pending_intents=%d backlog=%d",
					status.Ready,
					status.BlockedCleanup,
					status.InertCleanup,
					status.BlockedIntents,
					status.PendingIntents,
					backlog,
				)
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&maxJobs, "max-jobs", 20, "maximum cleanup jobs to process")
	return cmd
}

func newRequeueJobCommand() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "requeue-job <job-id>",
		Short: "Create a successor for a blocked, failed or cancelled cleanup job",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !yes {
				return fmt.Errorf("requeue-job creates new work; pass --yes to confirm")
			}
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			job, err := store.RequeueJob(cliAuditContext(store), args[0])
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(job)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "confirm creation of the successor job")
	return cmd
}

func newRecoveryStatusCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "recovery-status",
		Short: "Show whether long-term memory is ready or waiting for recovery",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			status, err := store.RecoveryStatus(context.Background())
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			if err := enc.Encode(status); err != nil {
				return err
			}
			if !status.Ready {
				return fmt.Errorf("memory recovery incomplete: %s", strings.Join(status.Issues, ","))
			}
			return nil
		},
	}
}

func newLedgerVerifyCommand() *cobra.Command {
	var backup string
	cmd := &cobra.Command{
		Use:   "ledger-verify",
		Short: "Verify a forget-ledger backup matches the active ledger identity",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(backup) == "" {
				return fmt.Errorf("--backup is required")
			}
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			result, verifyErr := store.VerifyLedgerBackup(backup)
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			if err := enc.Encode(result); err != nil {
				return err
			}
			return verifyErr
		},
	}
	cmd.Flags().StringVar(&backup, "backup", "", "path to a forget-ledger.db backup")
	return cmd
}

func newRotateLedgerKeyCommand() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rotate-ledger-key",
		Short: "Rotate the active HMAC key in forget-ledger.db while preserving historical keys",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			ledger := store.ForgetLedgerRef()
			if ledger == nil {
				return fmt.Errorf("forget ledger unavailable")
			}
			if !yes {
				return encodeJSON(cmd, map[string]any{
					"mode":          "preview",
					"ledger_uuid":   ledger.UUID(),
					"active_key_id": ledger.KeyID(),
					"key_ids":       ledger.KeyIDs(),
					"note":          "pass --yes to retire the active key and generate a new 32-byte HMAC key",
				})
			}
			oldKeyID, newKeyID, err := ledger.RotateKey(context.Background())
			if err != nil {
				return err
			}
			return encodeJSON(cmd, map[string]any{
				"mode":        "rotated",
				"ledger_uuid": ledger.UUID(),
				"old_key_id":  oldKeyID,
				"new_key_id":  newKeyID,
				"key_ids":     ledger.KeyIDs(),
			})
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "execute key rotation; without it this is a dry-run preview")
	return cmd
}

func newImportCommand() *cobra.Command {
	var from string
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Import a 0.3.x workspace (task records + session summaries)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if from == "" {
				return fmt.Errorf("--from is required")
			}
			store, cfg, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			reportPath := filepath.Join(cfg.Agents.Defaults.Workspace, "memory", "import-report.md")
			if err := os.MkdirAll(filepath.Dir(reportPath), 0o755); err != nil {
				return err
			}
			f, err := os.Create(reportPath)
			if err != nil {
				return err
			}
			defer f.Close()
			actor := "cli@local"
			if ledger := store.ForgetLedgerRef(); ledger != nil && ledger.UUID() != "" {
				actor = "cli@" + ledger.UUID()
			}
			mc := memstore.LegacyContext()
			mc.ActorID = actor
			svc := memstore.NewMemoryService(store, memstore.DefaultConfig(""))
			report, err := svc.ImportLegacy(cliAuditContext(store), mc, from, f)
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(report)
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "workspace directory to import from")
	return cmd
}

func newAuditCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "audit",
		Short: "Show memory counters, budgets, FTS and migration state",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, cfg, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			ctx := context.Background()
			o, err := store.Overview(ctx)
			if err != nil {
				return err
			}
			status, err := store.MigrationStatus(ctx)
			if err != nil {
				return err
			}
			fixedBudget := cfg.Memory.BudgetTokens * 50 / 100
			fixed, usage := store.BuildFixedContext(ctx, fixedBudget, cfg.Memory.InjectFictional,
				"pico", cfg.Memory.PrivateChannelExclusions)
			retrievalBudget := cfg.Memory.BudgetTokens - usage.TotalTokens
			if retrievalBudget < 200 {
				retrievalBudget = 200
			}
			retrieval := store.BuildRetrievalContext(ctx, "本质定调", "pico", retrievalBudget,
				cfg.Memory.InjectFictional, cfg.Memory.PrivateChannelExclusions)
			var uncategorized int
			if entries, err := store.List(ctx, memstore.SearchOptions{
				Status: memstore.StatusActive, Predicate: "待分类", Limit: 500,
			}); err == nil {
				uncategorized = len(entries)
			}
			fmt.Fprintf(cmd.OutOrStdout(),
				"total=%d active=%d pending=%d superseded=%d archived=%d db=%d bytes revision=%d\n",
				o.Total, o.Active, o.Pending, o.Superseded, o.Archived, o.DBSize, o.Revision)
			fmt.Fprintf(cmd.OutOrStdout(),
				"schema=%d tokenizer=%s fts_rows=%d relations=%d pinned=%d backups=%d\n",
				status.SchemaVersion, status.FTSTokenizer, status.FTSRows,
				status.Relations, status.PinnedCore, store.BackupCount())
			fmt.Fprintf(cmd.OutOrStdout(),
				"uncategorized_active=%d empty_predicate=%d empty_relationship_facet=%d\n",
				uncategorized, status.EmptyPredicate, status.EmptyRelationshipFacet)
			fmt.Fprintf(
				cmd.OutOrStdout(),
				"fixed_tokens=%d base_tokens=%d boundary_tokens=%d boundary_budget=%d boundary_cut=%d retrieval_tokens=%d fixed_chars=%d\n",
				usage.TotalTokens,
				usage.BaseTokens,
				usage.BoundaryTokens,
				usage.BoundaryBudget,
				usage.BoundaryCut,
				memstore.EstimateTokens(retrieval),
				len(fixed),
			)
			return nil
		},
	}
}

func newStatsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "stats",
		Short: "Print detailed memory statistics",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			o, err := store.Overview(context.Background())
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(o)
		},
	}
}

func newCompactCommand() *cobra.Command {
	var days int
	cmd := &cobra.Command{
		Use:   "compact",
		Short: "Archive expired and stale memories",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, cfg, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			if days <= 0 {
				days = cfg.Memory.EpisodicRetentionDays
			}
			n, err := store.Compact(context.Background(), days)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "archived %d entries\n", n)
			return nil
		},
	}
	cmd.Flags().IntVar(&days, "retention-days", 0, "episodic retention days")
	return cmd
}

func newExportCommand() *cobra.Command {
	var out string
	cmd := &cobra.Command{
		Use:   "export",
		Short: "Export memories as JSONL",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			entries, err := store.ExportEntries(context.Background(), memstore.SearchOptions{})
			if err != nil {
				return err
			}
			var f *os.File
			if out == "" {
				f = os.Stdout
			} else {
				f, err = os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
				if err != nil {
					return err
				}
				defer f.Close()
			}
			enc := json.NewEncoder(f)
			for _, e := range entries {
				if err := enc.Encode(e); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "output file (default stdout)")
	return cmd
}

func newRenderCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "render",
		Short: "Regenerate MEMORY.md from the SQLite store",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, cfg, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			ctx := context.Background()
			content, _ := store.BuildFixedContext(ctx, cfg.Memory.BudgetTokens, cfg.Memory.InjectFictional,
				"pico", nil)
			entries, _ := store.List(ctx, memstore.SearchOptions{Status: memstore.StatusActive, Limit: 100})
			var b strings.Builder
			if content == "" {
				b.WriteString("# Memory\n\n")
			} else {
				b.WriteString(content)
				b.WriteString("\n\n")
			}
			if len(entries) > 0 {
				b.WriteString("## 记忆条目\n")
				for _, e := range entries {
					b.WriteString("- [" + e.Layer + "/" + e.Realm + "] " + strings.TrimSpace(e.Text) + "\n")
				}
			}
			if content == "" && len(entries) == 0 {
				b.WriteString("(empty)\n")
			}
			path := filepath.Join(cfg.Agents.Defaults.Workspace, "memory", "MEMORY.md")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), path)
			return nil
		},
	}
}

func newTimelineCommand() *cobra.Command {
	var domainID, realm, audience string
	var limit int
	cmd := &cobra.Command{
		Use:   "timeline",
		Short: "List shared-experience timeline items (dated entries, milestones, clusters)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			items, err := store.ListTimeline(context.Background(), memstore.TimelineOptions{
				DomainID: domainID,
				Realm:    realm,
				Audience: audience,
				Limit:    limit,
			})
			if err != nil {
				return err
			}
			return encodeJSON(cmd, items)
		},
	}
	cmd.Flags().StringVar(&domainID, "domain", "", "filter by domain id")
	cmd.Flags().StringVar(&realm, "realm", "", "filter by realm")
	cmd.Flags().StringVar(&audience, "audience", "", "filter by audience")
	cmd.Flags().IntVar(&limit, "limit", 100, "maximum items to return")
	return cmd
}

func newSuggestClustersCommand() *cobra.Command {
	var domainID string
	var minMembers int
	cmd := &cobra.Command{
		Use:   "suggest-clusters",
		Short: "Suggest proposed topic clusters from unclustered active entries",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			clusters, err := store.SuggestTopicClusters(context.Background(), domainID, minMembers)
			if err != nil {
				return err
			}
			return encodeJSON(cmd, clusters)
		},
	}
	cmd.Flags().StringVar(&domainID, "domain", "", "domain id to scan")
	cmd.Flags().IntVar(&minMembers, "min-members", 3, "minimum unclustered entries per suggested cluster")
	return cmd
}

func newBackfillEmbeddingsCommand() *cobra.Command {
	var maxBatches int
	cmd := &cobra.Command{
		Use:   "backfill-embeddings",
		Short: "Backfill semantic embedding vectors for pending memory entries",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := internal.LoadConfig()
			if err != nil {
				return err
			}
			report, err := agent.BackfillEmbeddingVectors(cmd.Context(), cfg, maxBatches)
			if err != nil {
				return err
			}
			return encodeJSON(cmd, report)
		},
	}
	cmd.Flags().IntVar(&maxBatches, "max-batches", 0, "maximum batches to index (0 = all pending entries)")
	return cmd
}

func newSearchCommand() *cobra.Command {
	var limit int
	var domainID string
	cmd := &cobra.Command{
		Use:   "search <query>",
		Short: "Search active long-term memory entries",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, _, err := openStore()
			if err != nil {
				return err
			}
			defer store.Close()
			entries, err := store.Search(cmd.Context(), memstore.SearchOptions{
				Query:     args[0],
				Limit:     limit,
				DomainID:  domainID,
				AllLayers: true,
			})
			if err != nil {
				return err
			}
			return encodeJSON(cmd, entries)
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 20, "maximum entries to return")
	cmd.Flags().StringVar(&domainID, "domain", "", "filter by domain id")
	return cmd
}
