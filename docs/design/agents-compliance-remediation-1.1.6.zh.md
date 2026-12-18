# PicoClaw 1.1.6 合规审计整改方案

> 文档状态：待实施（仅方案，未改动业务代码）
> 代码核查基线：`c47093b2`（tag `v1.1.6`，分支 `main`）
> 依据：`/home/zemi/MyWork/picoclaw-audit/agents-compliance-audit-v1.1.6-2026-12-18.md` 及其二次复核修订
> 日期：2026-12-18
> 适用对象：开发、评审、测试与发布人员

## 0. 摘要

本方案只处理 1.1.6 符合性审计中已按源码复核确认的代码缺陷，不涉及新功能、Schema 变更、配置字段增删或依赖变更。审计结论为整体高度符合、无阻断性违规；需要修正的是**错误反馈完整性**（还原报告写入/读取、清理任务状态与回执持久化、对账阻塞写入），以及少量权限、签名与跨平台锁兜底问题。

整改按 4 个独立提交批次推进：

| 批次 | 范围 | 级别 | 预计文件 |
|---|---|---|---|
| 1 | 清理与对账持久化错误反馈（B） | 必须 | `pkg/memstore/cleanup.go`、`reconcile.go`、`cleanup_test.go`、`g3_reconcile_test.go`、`cmd/picoclaw/internal/memory/command.go`、`pkg/agent/memory_cleanup.go` |
| 2 | 记忆/整机还原报告写入与读取反馈（A） | 必须 | `pkg/memstore/backup.go`、`backup_test.go`、`pkg/statebackup/restore.go`、`full_test.go`、`web/backend/api/memory.go`、`memory_test.go` |
| 3 | 敏感文件权限告警、配置签名补齐、非主流平台锁兜底（D + 建议） | 建议 | `pkg/memstore/store.go`、`ledger.go`、`migrate.go`、`pkg/statebackup/archive.go`、`web/backend/api/gateway.go`、`gateway_test.go`、`pkg/resourcelock/lock_other.go` |
| 4 | 错误前缀、迁移注释与迁移时间戳时钟一致性（C/E/F） | 低 | `pkg/memstore/migrate.go`、`backup.go`、`import.go`、`search.go`、`migrate_test.go` |

不变边界：主库 Schema v4、配置 Schema v3；不删除、重命名任何已发布 JSON 配置字段；不新增依赖；不修改前端、i18n、文档站与版本号；不执行正式发布。

## 1. 源码事实基线

二次复核确认了以下缺陷与实现事实（基线 `c47093b2`）：

1. **A｜还原报告吞错**
   - 记忆还原：`pkg/memstore/backup.go:627-630` 调用 `_ = writeLastRestoreReport(memoryDir, report)`；`RestoreReport`（`:142-152`）无 `Warning` 字段；还原 intent 在写报告前已删除（`:611`），写失败无重试。
   - 整机还原：`pkg/statebackup/restore.go:298` 调用 `_ = writeLastReport(home, report)`；`RestoreReport`（`pkg/statebackup/full.go:96-106`）无 `Warning` 字段。
   - API：`web/backend/api/memory.go:1196`、`:1207` 分别用 `_` 忽略 `LastRestoreReport`/`LastReport` 读取错误。
   - 前端：`memory-page.tsx:2903-2919` 依据 `last_restore`/`last_full_restore` 显示最近还原与健康；实时门禁另有 `GET /api/memory/recovery`（`memory.go:756-767`、`memory-page.tsx:244-270`），不依赖报告文件。
2. **B｜清理与对账持久化吞错**
   - `pkg/memstore/cleanup.go` 11 处：`315`（BlockJob）、`326`（FailJob）、`332`（BlockJob）、`340`（BlockJob）、`349`（BlockJob）、`362`（FailJob）、`398`（SaveReceipts）、`399`（FailJob）、`425`（FailJob）、`432`（BlockJob）、`439`（BlockJob）。`:378` 续租除 `ErrJobLeaseLost` 外忽略续租错误。
   - `pkg/memstore/reconcile.go:78`、`:118` 的 `_ = s.ledger.MarkBlocked(...)` 失败被吞，且 `report.Blocked++` 已先递增。
   - `CleanupOutcome`（`cleanup.go:74-83`）现有字段为 `Backend/Removed/AlreadyAbsent/Unavailable/OutcomeUnknown/Sessions/Details/Receipts`；`cmd/picoclaw/internal/memory/command.go:590` 只检查 `Unavailable`/`OutcomeUnknown`；`pkg/agent/memory_cleanup.go:170-176` 只记录汇总字段。
3. **D｜权限告警缺失**
   - `pkg/memstore/store.go:268`（`memory.db`）、`ledger.go:230`（`forget-ledger.db`）、`migrate.go:182`（VACUUM 备份）、`statebackup/archive.go:41`（整机备份目录）、`:86`（整机归档）均忽略 `os.Chmod` 错误。
   - `Open` 在 chmod 前已执行 PRAGMA/bootstrap/`checkReadiness`/`ensureLedger`；`os.MkdirAll` 不会纠正已存在目录权限。
4. **配置签名缺口**
   - `web/backend/api/gateway.go:423` 的 `computeConfigSignature` `toolSignatures` 无 `SendTTS`、`Serial` 显式分支，仅经 `tool_scopes` 间接体现。`voice.go:154` 直接改 `cfg.Tools.SendTTS.Enabled`，若 `ChatScope` 不变则签名不变。
5. **非主流平台锁兜底**
   - `pkg/resourcelock/lock_other.go:12-16` 的 `tryLockFile` 直接 `return nil`，注释却称使用独占 token 文件；不支持 `flock`/`LockFileEx` 的平台实际不加锁。
6. **C｜错误前缀**
   - `pkg/memstore` 非测试代码共 36 处 `fmt.Errorf` 字面无 `memstore:`；扣除 8 处通过 `%w` 继承已带前缀错误的（`backup.go:568,602`、`recovery.go:193,197`、`search.go:208,211,218`、`service.go:146`），实际输出无前缀约 28 处：
     - `migrate.go:180,192,504,531,546,559,572,587,602,617,635,663,688,700,723,764,767,770`
     - `backup.go:987,1004,1047,1054,1061`
     - `import.go:102`
     - `search.go:133,138,141,199`
   - `ApplyMigration`（`migrate.go:1074-1081`）透传 `migrateSchema` 错误，也会返回 `backupWithRotation` 与裸 `db.ExecContext` 错误。
7. **E｜迁移注释**
   - `pkg/memstore/migrate.go:406-408` 写有 `idempotent and safe to call on every Open`；实际 `migrateSchema` 仅由 `ApplyMigration`（`:1079`）与 `RepairData`（`:1208`）调用，`Open` 对空库走 `bootstrapFresh`、对已有库走 `checkReadiness`。
8. **F｜迁移时钟**
   - `pkg/memstore/migrate.go:478-479` 与 `:497` 直接使用 `time.Now()`，未使用 `Store.now()`（`store.go:72-79`）。该值为 `last_migration_at`，由 `migrate.go:1017-1019` 读取、前端 `memory-page.tsx:1634-1638` 展示。

## 2. 批次 1：清理与对账持久化错误反馈（B）

### 2.1 `pkg/memstore/cleanup.go`

- `CleanupOutcome` 增加可选字段：
  ```go
  PersistenceErrors int `json:"persistence_errors,omitempty"`
  ```
- 新增内部记录函数（不改变 fail-closed 语义）：
  ```go
  func (o *CleanupOutcome) notePersistenceFailure(jobID, action string, err error) {
      o.PersistenceErrors++
      o.Details = append(o.Details, fmt.Sprintf("job %s: cannot persist %s: %v", jobID, action, err))
      logger.WarnCF("memstore", "cleanup persistence failed", map[string]any{
          "job_id": jobID, "action": action, "error": err.Error(),
      })
  }
  ```
- 上述 11 处 `_ =` 改为显式检查：失败时调用 `notePersistenceFailure`，`action` 分别使用 `block job`、`fail job`、`save receipts`。
- 续租 goroutine 使用局部错误变量记录所有非 `ErrJobLeaseLost` 错误（包括 `RenewJobLease` 返回的数据库错误）；`<-leaseDone` 同步后由主协程读取并计入 `PersistenceErrors`/`Details`，无数据竞争。
- 不修改既有 `Unavailable`/`Details` 的已有条目与顺序；仅在写失败时追加记录。

### 2.2 `pkg/memstore/reconcile.go`

- `:78`、`:118` 改为先处理错误：
  ```go
  if err := s.ledger.MarkBlocked(ctx, intent.Seq, "..."); err != nil {
      return report, fmt.Errorf("memstore: mark pending intent blocked: %w", err)
  }
  report.Blocked++
  ```
- 只有写成功才增加 `report.Blocked`，避免调用方看到“已阻塞”但账本仍为 `pending`。

### 2.3 调用方

- `cmd/picoclaw/internal/memory/command.go:590`：`cleanup` 的失败条件加入 `outcome.PersistenceErrors > 0`，错误文案增加 `persistence_errors=%d`；JSON 输出自动包含新字段。
- `pkg/agent/memory_cleanup.go:170-176`：日志字段增加 `persistence_errors`。

### 2.4 测试

- `pkg/memstore/g3_reconcile_test.go`：新增 `MarkBlocked` 失败用例（以只读/`PRAGMA query_only=ON` 类方式使 UPDATE 失败），断言返回错误且 `report.Blocked` 未虚假增加。
- `pkg/memstore/cleanup_test.go`：覆盖 `notePersistenceFailure` 的计数与 `Details`；对 `SaveReceipts` 失败场景断言输出包含持久化错误反馈。

## 3. 批次 2：还原报告写入与读取失败反馈（A）

### 3.1 记忆还原 `pkg/memstore/backup.go`

- `RestoreReport` 增加可选字段 `Warning string \`json:"warning,omitempty"\``。
- 将 `:629` 改为：
  ```go
  if err := writeLastRestoreReport(memoryDir, report); err != nil {
      report.Warning = "write last restore report failed: " + err.Error()
      logger.WarnCF("memstore", "failed to write last restore report", map[string]any{
          "error": err.Error(),
      })
  }
  return report, nil
  ```
- 不因报告写失败回滚已完成的数据替换，`Applied` 语义不变。

### 3.2 整机还原 `pkg/statebackup/restore.go`

- `RestoreReport`（`pkg/statebackup/full.go`）增加同样 `Warning` 字段。
- 将 `:298` 的 `_ = writeLastReport(home, report)` 改为同样的 `Warning` + 结构化 warn 日志处理。

### 3.3 API `web/backend/api/memory.go`

- `:1196`、`:1207` 不再用 `_` 忽略读取错误，改为与同函数其他读取一致的 `writeError(w, http.StatusInternalServerError, err.Error())`；损伤或不可读的报告不再被静默当作“无报告”。
- 不改前端类型与页面；CLI 返回的 `Warning` 随 JSON 输出，前端现有展示保持兼容。

### 3.4 测试

- `pkg/memstore/backup_test.go`：在 `memory/last-restore.json` 位置创建非空目录制造写入失败，断言还原仍 `Applied=true`、`Warning` 非空。
- `pkg/statebackup/full_test.go`：在 `home/last-full-restore.json` 位置制造同样失败，断言 `Applied=true`、`Warning` 非空。
- `web/backend/api/memory_test.go`：写入损坏的 `last-restore.json`，断言 `/api/memory/backups` 返回 `500` 而非静默成功。

**兼容性**：`warning` 为新增可选 JSON 字段，旧客户端忽略即可；无配置/数据库变更，不需要迁移。

## 4. 批次 3：权限告警、配置签名与锁兜底

### 4.1 敏感文件/目录 chmod 失败告警（D）

- `pkg/memstore/store.go` 增加内部小函数 `warnChmodFailure(role string, err error)`（日志使用已有 `pkg/logger`，无新依赖），对以下调用失败时记录 warn：
  - `store.go:268`（`memory.db`）
  - `ledger.go:230`（`forget-ledger.db`）
  - `migrate.go:182`（VACUUM 备份）
- `pkg/statebackup/archive.go:41,86` 同样记录 warn（该文件导入 logger 或复用内部 helper）。
- 采用“记录 warn 后继续”而非失败中止，避免不支持 Unix 权限语义的文件系统导致启动/备份不可用；符合审计建议的“至少记录 warn”。

### 4.2 `computeConfigSignature` 补齐 `SendTTS` / `Serial`

- `web/backend/api/gateway.go:423` 的 `toolSignatures` 增加：
  ```go
  if cfg.Tools.SendTTS.Enabled {
      toolSignatures = append(toolSignatures, "send_tts")
  }
  if cfg.Tools.Serial.Enabled {
      toolSignatures = append(toolSignatures, "serial")
  }
  ```
- 解决 `voice.go:154` 直接修改 `Enabled` 时 `ChatScope` 不变导致签名不变化、`gateway_restart_required` 不提示重启的问题。
- `web/backend/api/gateway_test.go`：新增测试，保留 `ChatScope` 不变仅切换 `SendTTS.Enabled`/`Serial.Enabled`，断言签名变化。

### 4.3 `pkg/resourcelock/lock_other.go` 兜底不再静默成功

- 将 `tryLockFile` 的 `return nil` 改为返回明确错误（如 `resourcelock: file locking is not supported on this platform`），修正注释；`unlockFile` 保持无操作。
- 对发布目标平台（linux/windows/darwin/freebsd/netbsd）无行为影响；不支持 `flock`/`LockFileEx` 的平台改为失败关闭。
- 验证：`GOOS=illumos go build ./pkg/resourcelock` 覆盖 `lock_other` 编译分支，正常平台现有锁测试照跑。

## 5. 批次 4：错误前缀、注释与迁移时钟一致性（C/E/F）

### 5.1 统一 `memstore:` 前缀（C）

仅补齐已核实的 28 处实际无前缀错误前缀，不触碰通过 `%w` 继承已带前缀哨兵的 8 处。同时给 `backupWithRotation` 的裸 `MkdirAll` 返回与 `ApplyMigration` 的 backup/meta 执行错误加上 `memstore:` 包装。新增测试断言典型迁移/备份错误的 `Error()` 以 `memstore:` 开头。

### 5.2 注释修正（E）

- `pkg/memstore/migrate.go:406-408` 将 `safe to call on every Open` 改为“幂等，仅供显式维护入口 `ApplyMigration`/`RepairData` 调用；`Open` 不自动迁移”。

### 5.3 迁移时间戳使用 Store 时钟（F）

- `pkg/memstore/migrate.go:479`、`:497` 改为 `s.now()`；仅覆盖这两处显式持久化时间戳与同事务的 `now`，其他运行时 `time.Now()` 路径不在本批次扩散。
- `pkg/memstore/migrate_test.go`：对 v3 fixture 调用 `SetClock` 后执行迁移，断言 `last_migration_at` 等于注入值。

## 6. 验证门禁

实施后依次执行并记录结果：

1. `gofmt -l` 检查改动文件；`git --no-pager diff --check`。
2. `go build -tags 'stdjson,goolm' ./...`
3. `go vet -tags 'stdjson,goolm' ./pkg/... ./cmd/... ./web/backend/...`
4. `go test -tags 'stdjson,goolm' -count=1 -timeout=300s ./pkg/memstore ./pkg/statebackup ./pkg/agent ./cmd/picoclaw/internal/memory ./pkg/cron ./pkg/config ./web/backend/api`
5. `CGO_ENABLED=1 go test -race -tags 'stdjson,goolm' -count=1 -timeout=5m ./pkg/memstore ./pkg/statebackup ./web/backend/api`
6. `GOOS=illumos go build ./pkg/resourcelock`（验证非主流平台分支）。
7. 本方案不改前端、文档站、配置与 schema，因此不触发前端构建与文档 lint。

## 7. 风险与回滚

| 批次 | 风险 | 缓解与回滚 |
|---|---|---|
| 1 清理/对账 | `MarkBlocked` 失败改为返回错误，调用方会显式失败而非继续 | 失败关闭语义更严格；单独提交，出问题 `git revert`；现有成功路径测试不变 |
| 2 还原报告 | 新增 `warning` 字段；API 损坏报告从 200 变 500 | 仅影响错误路径，正常还原不变；字段可选向后兼容；单独提交可回滚 |
| 3 D/签名/锁 | 签名变化可能让原本不提示重启的设置开始提示；非支持平台锁不再静默 | 行为更正且仅影响对应开关/平台；现有发布目标不受 `lock_other` 影响；单独提交 |
| 4 前缀/时钟 | 错误文案变化可能影响精确字符串断言；时钟变为可注入 | 已检查现有测试均为子串断言；生产值不变；单独提交 |

## 8. 不在范围

- 前端 `warning` 文案与 i18n、文档站重建。
- Schema 迁移、配置字段增删、版本号修改与发布动作。
- 审计未列入或未确认的其他静默错误（如 `extract.go` 关系写入、`usage.go` 统计提交等），避免扩大范围。
- 真实 LLM/TTS/渠道租户验收与部署操作。
