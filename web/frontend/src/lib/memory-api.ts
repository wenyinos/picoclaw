import { launcherFetch, requestJson } from "@/api/http"

export interface MemoryEntry {
  id: string
  realm: string
  layer: string
  scope: string
  audience: string
  subject?: string
  predicate?: string
  facet?: string
  value?: string
  text: string
  importance: number
  emotional_weight: number
  confidence: number
  status: string
  expires_at?: number
  created_at: number
  updated_at: number
  occurrences: number
  sources?: {
    source_type: string
    session_key?: string
    created_at: number
    evidence_text?: string
    user_confirmed?: boolean
  }[]
  domain_id?: string
  row_revision?: number
  pinned_core?: boolean
  sensitivity?: string
  evidence_status?: string
  freshness?: string
  relationship_keys?: string[]
}

export interface MemoryForgetPreview {
  entry_id: string
  content_hash: string
  sources: number
  relations: number
  cluster_ids?: string[]
  summaries: number
  already_gone: boolean
  relationship_keys?: string[]
  ledger_seq?: number
  request_id?: string
}

export interface MemoryLedgerHealth {
  available: boolean
  path?: string
  ledger_uuid?: string
  key_id?: string
  pending?: number
  reason?: string
}

export interface MemoryReplayPreview {
  scanned: number
  eligible: number
  blocked: number
  unapproved: number
  unsupported: number
  already_absent: number
  entries_removable: number
  intents: {
    seq: number
    request_id: string
    status: string
    domain_id: string
    state: string
    reason_code?: string
    cleanup_only?: boolean
    targets?: {
      entry_id: string
      domain_id: string
      expected_revision?: number
      state: string
      reason_code?: string
    }[]
  }[]
}

export interface MemoryReplayResult {
  removed: number
  already_absent: number
  cleanup_jobs: number
  blocked: number
  unapproved: number
  unsupported: number
}

export interface MemoryRecoveryStatus {
  ready: boolean
  schema_ready: boolean
  ledger_ready: boolean
  domain_registry_ok: boolean
  pending_intents: number
  blocked_intents: number
  blocked_cleanup: number
  inert_cleanup: number
  pending_cleanup: number
  running_cleanup: number
  legacy_closed_cleanup: number
  orphan_entries: number
  issues?: string[]
  checked_at: number
}

export interface MemoryUpgradeStep {
  code: string
  title: string
  detail: string
}

export interface MemoryUpgradePreview {
  from_schema_version: number
  target_schema_version: number
  schema_ready: boolean
  ledger_ready: boolean
  default_domain_missing: boolean
  orphan_entries: number
  legacy_cleanup_jobs?: {
    job_id: string
    state: string
    attempts: number
  }[]
  pending_cleanup: number
  running_cleanup: number
  pending_intents: number
  blocked_intents: number
  steps: MemoryUpgradeStep[]
  blocking_reasons?: string[]
  can_complete: boolean
  recovery: MemoryRecoveryStatus
}

export interface MemoryUpgradeReport {
  previous_schema_version: number
  schema_version: number
  backup: string
  closed_legacy_jobs: number
  closed_job_ids?: string[]
  residual_risk: boolean
  residual_message?: string
  restart_required: boolean
  ready: boolean
  recovery: MemoryRecoveryStatus
}

export interface MemoryDomain {
  domain_id: string
  owner_principal_id?: string
  scope_key?: string
  status: string
  policy_epoch: number
  created_at: number
  updated_at: number
}

export interface MemoryDomainRoute {
  channel?: string
  chat_id?: string
  domain_id: string
}

export interface MemorySummaryClaim {
  claim_id: string
  text: string
  entry_ids: string[]
}

export interface MemorySummaryVersion {
  id: number
  cluster_id: string
  domain_id?: string
  version: number
  generation: number
  summary: string
  claims?: MemorySummaryClaim[]
  confidence: number
  status: string
  created_at: number
}

export interface MemoryCluster {
  id: string
  realm: string
  title: string
  topic?: string
  status: string
  created_at: number
  updated_at: number
  generation?: number
  stage_start?: number
  stage_end?: number
}

export interface MemoryTimelineItem {
  kind: "entry" | "milestone" | "cluster"
  timestamp: number
  end_timestamp?: number
  title?: string
  text?: string
  realm: string
  layer?: string
  audience?: string
  domain_id: string
  entry_id?: string
  cluster_id?: string
  evidence_count: number
}

export interface MemoryCommitment {
  id: string
  domain_id?: string
  text: string
  status: string
  due_at?: number
  due_timezone?: string
  revision: number
  created_at: number
  updated_at: number
}

export interface MemoryJob {
  job_id: string
  kind: string
  state: string
  attempts: number
  priority: number
  last_error?: string
}

export interface MemoryChangePlan {
  plan_id: string
  action: string
  target_kind?: string
  target_id: string
  expected_revision: number
  params_digest?: string
  payload?: string
  status: string
  approved_by?: string
  expires_at: number
  created_at: number
  executed_at?: number
}

export interface MemoryOverview {
  total: number
  active: number
  pending: number
  superseded: number
  archived: number
  injected_tokens: number
  revision: number
  db_size: number
}

export interface RelationshipValue {
  key: string
  value: string
  valid_from: number
  confidence: number
}

export interface RelationshipStageValue {
  stage: string
  since?: number
  confidence?: number
  confirmed_by?: string
}

export interface RelationshipStageCandidate {
  stage: string
  score: number
  reasons?: string[]
  evaluated_at: number
  rejected_at?: number
}

export interface CompanionMoodState {
  valence: number
  energy: number
  reason?: string
  base_at: number
}

export interface RelationshipEvidence {
  active_days: number
  message_count: number
  night_messages: number
  thanks: number
  ai_mentions: number
  daily_count?: number
}

export interface Persona {
  id: string
  name: string
  version: number
  content: string
  active: boolean
  realm: string
  audience: string
  scope: string
  domain_id?: string
  created_at: number
}

export interface MemoryMigrationStatus {
  schema_version: number
  current_version: number
  needs_migration: boolean
  needs_schema_migration: boolean
  needs_data_migration: boolean
  empty_predicate: number
  empty_relationship_facet: number
  relationship: number
  personas: number
  pinned_core: number
  relations: number
  fts_rows: number
  fts_tokenizer?: string
  total: number
  active: number
  db_path: string
  db_size: number
  backup?: string
  last_migration_at?: number
  domains?: number
  origin_events?: number
  jobs?: number
  dependencies?: number
  optional_migrations?: string[]
}

export interface MemoryMigrationReport {
  previous_schema_version: number
  schema_version: number
  total: number
  active: number
  empty_predicate: number
  updated_predicates: number
  mapped_relationships: number
  mapped_predicates: number
  reclassified: number
  restored: number
  backfilled_sources: number
  dropped_orphan_sources: number
  dropped_orphan_supersedes: number
  fts_rows: number
  fts_tokenizer: string
  backup: string
  sources_rebuilt?: number
  domains_created?: number
  entries_with_domain?: number
}

export interface MemoryRepairFilter {
  realm?: string
  layer?: string
  status?: string
  audience?: string
  query?: string
}

export interface MemoryRepairTarget {
  realm: string
  layer: string
  audience?: string
}

export interface MemoryRepairPreview {
  count: number
  entries: MemoryEntry[]
  filter_fingerprint: string
  revision: number
}

export interface MemoryRepairResult {
  updated: number
  backup: string
}

export interface MemorySettings {
  enabled: boolean
  db_path?: string
  budget_tokens?: number
  auto_extract: boolean
  extract_model?: string
  private_channel_exclusions?: string[]
  private_channels?: string[]
  available_channels?: string[]
  available_web_channels?: string[]
  boundary_proposal_channels?: string[]
  inject_fictional: boolean
  review_required: boolean
  episodic_retention_days?: number
  sensitivity_capture?: string
  ledger_path?: string
  summary_enabled?: boolean
  llm_extraction_enabled?: boolean
  semantic_retrieval_enabled?: boolean
  proactive_recall_enabled?: boolean
  proactive_daily_limit?: number
  proactive_topic_cooldown_days?: number
  proactive_silence_hours?: number
  embedding_model?: string
  semantic_min_similarity?: number
  retrieval_min_score?: number
  domain_routes?: MemoryDomainRoute[]
  allowed_chat_recipients?: string[]
  allow_tool_forwarding?: boolean
  companion_mood_enabled?: boolean
  companion_mood_half_life_hours?: number
  relationship_stage_enabled?: boolean
  narrative_enabled?: boolean
  backup_retention?: number
  backup_auto_enabled?: boolean
  backup_interval_hours?: number
}

export interface MemoryBackupInfo {
  name: string
  size: number
  created_at: string
  schema_version: number
  scope?: string
  files?: number
  excluded?: string[]
  error?: string
  warning?: string
}

export interface FullRestoreStatus {
  pending: boolean
  archive_name?: string
  archive_size?: number
  sha256?: string
  requested_at?: string
  target_workspace?: string
  migrate: boolean
  restart_required: boolean
}

export interface RestoreHealth {
  ready: boolean
  schema_ready: boolean
  ledger_ready: boolean
  pending_intents: number
  blocked_intents: number
  pending_cleanup: number
  blocked_cleanup: number
  issues?: string[]
}

export interface RestoreReport {
  applied: boolean
  archive_name?: string
  schema_version?: number
  migrated?: boolean
  ledger_replaced?: boolean
  rollback_dir?: string
  restored_at?: string
  health?: RestoreHealth
}

export interface FullRestoreReport extends RestoreReport {
  config_path?: string
  workspace?: string
}

export interface MemoryRestoreStatus {
  pending: boolean
  archive_name?: string
  archive_size?: number
  sha256?: string
  schema_version?: number
  migrate: boolean
  requested_at?: string
  restart_required: boolean
}

export interface EmbeddingBackfillResult {
  model: string
  processed: number
  remaining: number
  chunks_processed?: number
  chunks_remaining?: number
}

function request<T>(path: string, init?: RequestInit): Promise<T> {
  return requestJson<T>(path, {
    ...init,
    formatError: (res, rawText) => rawText || `request failed: ${res.status}`,
  })
}

export const memoryApi = {
  overview: (signal?: AbortSignal) =>
    request<MemoryOverview>("/api/memory/overview", { signal }),
  entries: (params: Record<string, string> = {}, signal?: AbortSignal) => {
    const q = new URLSearchParams(params).toString()
    return request<{ entries: MemoryEntry[] }>(`/api/memory/entries?${q}`, {
      signal,
    })
  },
  addEntry: (body: Partial<MemoryEntry>) =>
    request<{ action: string; entry?: MemoryEntry }>("/api/memory/entries", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  updateEntry: (id: string, body: Partial<MemoryEntry>) =>
    request<MemoryEntry>(
      `/api/memory/entries/${encodeURIComponent(String(id))}`,
      {
        method: "PUT",
        body: JSON.stringify(body),
      },
    ),
  archiveEntry: (id: string) =>
    request<{ status: string }>(
      `/api/memory/entries/${encodeURIComponent(String(id))}/archive`,
      {
        method: "POST",
      },
    ),
  restoreEntry: (id: string) =>
    request<{ status: string }>(
      `/api/memory/entries/${encodeURIComponent(String(id))}/restore`,
      {
        method: "POST",
      },
    ),
  review: (kind = "pending", signal?: AbortSignal) => {
    const q = new URLSearchParams({ kind }).toString()
    return request<{ entries: MemoryEntry[] }>(`/api/memory/review?${q}`, {
      signal,
    })
  },
  resolveReview: (id: string, action: string, targetId?: string) =>
    request<{ status: string }>(
      `/api/memory/review/${encodeURIComponent(String(id))}/resolve`,
      {
        method: "POST",
        body: JSON.stringify({ action, target_id: targetId }),
      },
    ),
  relationship: (signal?: AbortSignal) =>
    request<{ values: RelationshipValue[] }>("/api/memory/relationship", {
      signal,
    }),
  setRelationship: (key: string, value: string, confidence = 0.9) =>
    request<{ status: string }>("/api/memory/relationship", {
      method: "PUT",
      body: JSON.stringify({ key, value, confidence }),
    }),
  confirmStage: (expectedEvaluatedAt: number) =>
    request<{ stage: RelationshipStageValue }>(
      "/api/memory/relationship/stage",
      {
        method: "POST",
        body: JSON.stringify({
          action: "confirm",
          expected_evaluated_at: expectedEvaluatedAt,
        }),
      },
    ),
  rejectStage: (expectedEvaluatedAt: number) =>
    request<{ stage: RelationshipStageValue }>(
      "/api/memory/relationship/stage",
      {
        method: "POST",
        body: JSON.stringify({
          action: "reject",
          expected_evaluated_at: expectedEvaluatedAt,
        }),
      },
    ),
  exitGuard: (targetStage: string) =>
    request<{ stage: RelationshipStageValue }>(
      "/api/memory/relationship/stage",
      {
        method: "POST",
        body: JSON.stringify({
          action: "exit_guard",
          target_stage: targetStage,
        }),
      },
    ),
  evaluateStage: () =>
    request<{ candidate: RelationshipStageCandidate | null }>(
      "/api/memory/relationship/stage",
      {
        method: "POST",
        body: JSON.stringify({ action: "evaluate" }),
      },
    ),
  deleteRelationshipKey: (key: string) =>
    request<{ status: string }>("/api/memory/relationship", {
      method: "DELETE",
      body: JSON.stringify({ key }),
    }),
  persona: (signal?: AbortSignal) =>
    request<{ personas: Persona[]; active: Persona | null }>(
      "/api/memory/persona",
      { signal },
    ),
  savePersona: (
    name: string,
    content: string,
    activate = true,
    realm = "real",
    audience = "private",
    scope = "user",
    domainId = "",
  ) =>
    request<Persona>("/api/memory/persona", {
      method: "PUT",
      body: JSON.stringify({
        id: "default",
        name,
        content,
        activate,
        realm,
        audience,
        scope,
        domain_id: domainId,
      }),
    }),
  settings: (signal?: AbortSignal) =>
    request<MemorySettings>("/api/memory/settings", { signal }),
  saveSettings: (settings: MemorySettings) => {
    // available_channels is server-computed and read-only; never send it back.
    const payload: MemorySettings = { ...settings }
    delete payload.available_channels
    return request<MemorySettings>("/api/memory/settings", {
      method: "PUT",
      body: JSON.stringify(payload),
    })
  },
  backups: (signal?: AbortSignal) =>
    request<{
      backups: MemoryBackupInfo[]
      restore: MemoryRestoreStatus
      last_restore?: RestoreReport | null
      full_backups?: MemoryBackupInfo[]
      full_restore?: FullRestoreStatus
      last_full_restore?: FullRestoreReport | null
    }>("/api/memory/backups", { signal }),
  createBackup: (scope: "memory" | "full" = "memory") =>
    request<{
      backup?: MemoryBackupInfo
      backups?: MemoryBackupInfo[]
      full_backup?: MemoryBackupInfo
      full_backups?: MemoryBackupInfo[]
    }>("/api/memory/backups", {
      method: "POST",
      body: JSON.stringify({ scope }),
    }),
  restoreBackup: (
    name: string,
    migrate: boolean,
    scope: "memory" | "full" = "memory",
  ) =>
    request<MemoryRestoreStatus | FullRestoreStatus>(
      "/api/memory/backups/restore",
      {
        method: "POST",
        body: JSON.stringify({ name, migrate, scope, confirm: true }),
      },
    ),
  cancelRestore: (scope: "memory" | "full" = "memory") => {
    const q = new URLSearchParams({ scope }).toString()
    return request<MemoryRestoreStatus | FullRestoreStatus>(
      `/api/memory/backups/restore?${q}`,
      { method: "DELETE" },
    )
  },
  backupDownloadUrl: (name: string, scope: "memory" | "full" = "memory") => {
    const q = new URLSearchParams({ scope }).toString()
    return `/api/memory/backups/${encodeURIComponent(name)}/download?${q}`
  },
  uploadBackup: async (file: File, scope: "memory" | "full" = "memory") => {
    const form = new FormData()
    form.append("file", file)
    form.append("scope", scope)
    const q = new URLSearchParams({ scope }).toString()
    const res = await launcherFetch(`/api/memory/backups/upload?${q}`, {
      method: "POST",
      body: form,
    })
    if (!res.ok) {
      const text = await res.text()
      throw new Error(text || `${res.status} ${res.statusText}`)
    }
    return res.json() as Promise<{
      backup?: MemoryBackupInfo
      backups?: MemoryBackupInfo[]
      full_backup?: MemoryBackupInfo
      full_backups?: MemoryBackupInfo[]
    }>
  },
  exportUrl: (params?: {
    q?: string
    realm?: string
    layer?: string
    status?: string
    audience?: string
    scope?: string
  }) => {
    const q = new URLSearchParams()
    if (params?.q) q.set("q", params.q)
    if (params?.realm) q.set("realm", params.realm)
    if (params?.layer) q.set("layer", params.layer)
    if (params?.status) q.set("status", params.status)
    if (params?.audience) q.set("audience", params.audience)
    if (params?.scope) q.set("scope", params.scope)
    const qs = q.toString()
    return `/api/memory/export${qs ? `?${qs}` : ""}`
  },
  ops: (limit = 20, signal?: AbortSignal) => {
    const q = new URLSearchParams({ limit: String(limit) }).toString()
    return request<{
      operations: Array<{
        id?: number
        op?: string
        action?: string
        target_id?: string
        entry_id?: string
        actor?: string
        reason?: string
        created_at?: number
      }>
    }>(`/api/memory/ops?${q}`, { signal })
  },
  backfillEmbeddings: () =>
    request<EmbeddingBackfillResult>("/api/memory/embeddings/backfill", {
      method: "POST",
    }),
  repairPreview: (filter: MemoryRepairFilter) =>
    request<MemoryRepairPreview>("/api/memory/repair/preview", {
      method: "POST",
      body: JSON.stringify(filter),
    }),
  repairApply: (
    filter: MemoryRepairFilter,
    target: MemoryRepairTarget,
    guard: {
      filter_fingerprint: string
      expected_count: number
      expected_revision: number
    },
  ) =>
    request<MemoryRepairResult>("/api/memory/repair/apply", {
      method: "POST",
      body: JSON.stringify({ filter, target, ...guard }),
    }),
  upgradePreview: (signal?: AbortSignal) =>
    request<MemoryUpgradePreview>("/api/memory/upgrade/preview", { signal }),
  upgradeApply: () =>
    request<MemoryUpgradeReport>("/api/memory/upgrade/apply", {
      method: "POST",
      body: JSON.stringify({ confirm: true }),
    }),
  migrationStatus: (signal?: AbortSignal) =>
    request<MemoryMigrationStatus>("/api/memory/migration/status", { signal }),
  migrationApply: () =>
    request<MemoryMigrationReport>("/api/memory/migration/apply", {
      method: "POST",
      body: JSON.stringify({ confirm: true }),
    }),
  compact: () =>
    request<{ archived: number }>("/api/memory/compact", { method: "POST" }),

  // V4 governance and long-term understanding.
  inspectEntry: (id: string, signal?: AbortSignal) =>
    request<{
      entry: MemoryEntry
      sources: MemoryEntry["sources"]
      relations: unknown[]
      operations: unknown[]
      clusters: string[]
    }>(`/api/memory/entries/${encodeURIComponent(String(id))}/inspect`, {
      signal,
    }),
  correctEntry: (id: string, body: Record<string, unknown>) =>
    request<{ action: string; entry?: MemoryEntry }>(
      `/api/memory/entries/${encodeURIComponent(String(id))}/correct`,
      { method: "POST", body: JSON.stringify(body) },
    ),
  forgetEntry: (id: string, dryRun = true, expectedRevision = 0) =>
    request<MemoryForgetPreview>(
      `/api/memory/entries/${encodeURIComponent(String(id))}/forget`,
      {
        method: "POST",
        body: JSON.stringify({
          dry_run: dryRun,
          confirm: !dryRun,
          expected_revision: expectedRevision,
        }),
      },
    ),
  domains: (signal?: AbortSignal) =>
    request<{ domains: MemoryDomain[] }>("/api/memory/domains", { signal }),
  createDomain: (body: { domain_id: string; scope_key?: string }) =>
    request<MemoryDomain>("/api/memory/domains", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  ledgerHealth: (signal?: AbortSignal) =>
    request<MemoryLedgerHealth>("/api/memory/ledger/health", { signal }),
  replayForgetPreview: () =>
    request<MemoryReplayPreview>("/api/memory/ledger/replay", {
      method: "POST",
      body: JSON.stringify({ dry_run: true }),
    }),
  replayForget: () =>
    request<MemoryReplayResult>("/api/memory/ledger/replay", {
      method: "POST",
      body: JSON.stringify({ confirm: true }),
    }),
  clusters: (signal?: AbortSignal) =>
    request<{ clusters: MemoryCluster[] }>("/api/memory/clusters", { signal }),
  suggestClusters: (domainId?: string, minMembers?: number) =>
    request<{ clusters: MemoryCluster[] }>("/api/memory/clusters/suggest", {
      method: "POST",
      body: JSON.stringify({
        domain_id: domainId || undefined,
        min_members: minMembers || undefined,
      }),
    }),
  approveCluster: (id: string) =>
    request<{ status: string; id: string }>(
      `/api/memory/clusters/${encodeURIComponent(String(id))}/approve`,
      {
        method: "POST",
      },
    ),
  timeline: (
    params?: {
      domain_id?: string
      realm?: string
      audience?: string
      start_at?: number
      end_at?: number
      limit?: number
    },
    signal?: AbortSignal,
  ) => {
    const q = new URLSearchParams()
    if (params?.domain_id) q.set("domain_id", params.domain_id)
    if (params?.realm) q.set("realm", params.realm)
    if (params?.audience) q.set("audience", params.audience)
    if (params?.start_at !== undefined)
      q.set("start_at", String(params.start_at))
    if (params?.end_at !== undefined) q.set("end_at", String(params.end_at))
    if (params?.limit !== undefined) q.set("limit", String(params.limit))
    const qs = q.toString()
    return request<{ items: MemoryTimelineItem[] }>(
      `/api/memory/timeline${qs ? `?${qs}` : ""}`,
      { signal },
    )
  },
  createCluster: (body: Partial<MemoryCluster>) =>
    request<MemoryCluster>("/api/memory/clusters", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  addClusterMembers: (id: string, entryIds: string[]) =>
    request<{ added: number }>(
      `/api/memory/clusters/${encodeURIComponent(String(id))}/members`,
      {
        method: "POST",
        body: JSON.stringify({ entry_ids: entryIds }),
      },
    ),
  generateSummary: (id: string) =>
    request<MemorySummaryVersion>(
      `/api/memory/clusters/${encodeURIComponent(String(id))}/summaries`,
      {
        method: "POST",
      },
    ),
  summaries: (id: string, signal?: AbortSignal) =>
    request<{ summaries: MemorySummaryVersion[] }>(
      `/api/memory/clusters/${encodeURIComponent(String(id))}/summaries`,
      { signal },
    ),
  summaryEvidence: (id: number, signal?: AbortSignal) =>
    request<{ entries: MemoryEntry[] }>(
      `/api/memory/summaries/${encodeURIComponent(String(id))}/evidence`,
      { signal },
    ),
  commitments: (includeClosed = false, signal?: AbortSignal) => {
    const q = new URLSearchParams({
      include_closed: String(includeClosed),
    }).toString()
    return request<{ commitments: MemoryCommitment[] }>(
      `/api/memory/commitments?${q}`,
      { signal },
    )
  },
  createCommitment: (body: Partial<MemoryCommitment>) =>
    request<MemoryCommitment>("/api/memory/commitments", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  setCommitmentStatus: (id: string, status: string, evidence: string) =>
    request<MemoryCommitment>(
      `/api/memory/commitments/${encodeURIComponent(String(id))}/status`,
      {
        method: "POST",
        body: JSON.stringify({ status, evidence }),
      },
    ),
  jobs: (signal?: AbortSignal) =>
    request<{
      jobs: MemoryJob[]
      stats: Record<string, number>
      receipts: Record<string, Record<string, number>>
    }>("/api/memory/jobs", { signal }),
  requeueJob: (id: string) =>
    request<MemoryJob>(
      `/api/memory/jobs/${encodeURIComponent(String(id))}/requeue`,
      {
        method: "POST",
        body: JSON.stringify({ confirm: true }),
      },
    ),
  recovery: (signal?: AbortSignal) =>
    request<MemoryRecoveryStatus>("/api/memory/recovery", { signal }),
  plans: (status = "pending", signal?: AbortSignal) => {
    const q = new URLSearchParams({ status }).toString()
    return request<{ plans: MemoryChangePlan[] }>(`/api/memory/plans?${q}`, {
      signal,
    })
  },
  approvePlan: (id: string) =>
    request<MemoryChangePlan>(
      `/api/memory/plans/${encodeURIComponent(String(id))}/approve`,
      {
        method: "POST",
      },
    ),
  rejectPlan: (id: string) =>
    request<MemoryChangePlan>(
      `/api/memory/plans/${encodeURIComponent(String(id))}/reject`,
      {
        method: "POST",
      },
    ),
}
