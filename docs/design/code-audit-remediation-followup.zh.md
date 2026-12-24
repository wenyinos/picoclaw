# PicoClaw 代码审计整改后续计划

> 文档状态：后续计划（1.2.7 整改完成后整理）
> 审计基线：`/home/zemi/文档/picoclaw-code-audit-report.md`（2026-12-24，HEAD `3c9556ef`）
> 代码基线：`v1.2.6` 之后的本地整改提交，主库 Schema v4、配置 Schema v3 不变
> 适用对象：开发、评审与发布人员

## 0. 结论

四个 Major 已全部处理：

- C-1：锁语义已在 `docs/guides/memory*` 与代码注释中说明（`4af229e0`）。
- M-1：`pinned_core` 的 `realm`/`layer` 变更受可信 Force 守卫，boundary supersede 走提案路径（`cc0672ea`）。
- M-2：Docker 镜像通过 compose `user:` 以非 root 运行（`bae2d856`、`a40c9c23`）。
- M-3：PR/Release 工作流移除 `pnpm audit` 的 `continue-on-error`，并补齐权限与显式 secrets（`4eec4bc8`）。

M-4/M-5 经复核为非问题；M-6/M-7 为已知权衡且失败会返回错误。Minor 中影响安全、数据一致性、可观测性或前端正确性的条目已修复；本文记录**尚未修复**的条目及原因，作为后续独立任务的输入，不代表已实现。

## 1. 已修复条目对照

| 条目 | 处理提交 / 说明 |
|------|-----------------|
| M-1、R-6 | `cc0672ea` |
| M-2 | `bae2d856`、`a40c9c23` |
| M-3、I-1、I-2、I-3、I-13 | `4eec4bc8` |
| S-1、S-2、S-3、S-5、S-6、I-14 | `03b7772a` |
| R-2、R-3、R-4、R-5、R-7 | `0b46deea` |
| A-2 | `2041646e` |
| A-3、C-6、Cron 保存失败恢复 schedule | `f389a692` |
| C-2 之外的 I-4（TOS 回滚失败） | `d834f4ac` |
| I-6、I-7 | `e2d7fc00` |
| I-8、I-9、I-10 | `e816f723` |
| G-1、G-2、G-3、G-7、G-9 | `61c1a03f` |
| X-3、X-4、X-5、X-6 | `63d561cc` |
| F-1 至 F-4 | `f9c6c150` |
| F-5 聊天列表虚拟化 | `@tanstack/react-virtual` + `features/chat/virtualize.ts` |
| I-12 `/health` PID 暴露 | 方案 A：仅携带有效 Bearer token 的请求返回 PID，未认证探测只返回状态与运行时长 |

G-8 经代码核实为不实条目：微信 context token 与 state 已通过 `fileutil.WriteFileAtomic` 写入（0600），无需修复。

## 2. 未处理条目

### 2.1 安全与鉴权

| 条目 | 位置 | 当前状态与原因 | 后续方向 |
|------|------|----------------|----------|
| S-4 | `pkg/updater/updater_download.go` | 更新器只接受官方仓库并强制 SHA-256，但校验和与资产同源，无发布者签名；主人已明确移除 minisign，避免额外摩擦 | 若未来恢复签名校验，需独立设计密钥分发与升级路径，不在普通整改中引入 |
| S-7 | `pkg/tools/shell.go` | deny 正则只是辅助，真实隔离依赖 workspace 校验与 bwrap；已在 AGENTS §4.10 文档化 | 保持文档约束，不尝试用正则表达完整沙箱 |
| S-8 | `pkg/identity/identity.go` | 纯数字 allow-list 匹配沿用现有跨平台兼容语义 | 如需更严格身份匹配，需评估已有配置迁移与多渠道兼容 |

### 2.2 并发与状态

| 条目 | 位置 | 当前状态与原因 | 后续方向 |
|------|------|----------------|----------|
| C-2 | `pkg/resourcelock/lock.go` | `Handle.Release()` 释放锁/关闭文件失败时被忽略；调用方无恢复动作 | 可改为记录告警日志并保留首个错误，需确认所有调用方签名 |
| C-3 | `pkg/state/state.go` | Manager 持锁期间执行文件 I/O，锁粒度偏粗；当前调用频率低 | 改为锁内拷贝状态、锁外原子写，需保证并发更新顺序 |
| C-4 | `pkg/cron/service.go` | `checkJobs` 解锁后异步执行任务，执行期间状态可能与后续 tick 不一致；保存失败路径已恢复 schedule | 需要明确任务运行态与持久化的单一所有权，属于调度器设计调整 |
| C-5 | `pkg/cron/service.go` | `generateID` 仅在 `crypto/rand` 失败时回退时间戳，理论冲突概率低 | 回退路径可加入进程内计数器或随机后缀 |

### 2.3 渠道与网关

| 条目 | 位置 | 当前状态与原因 | 后续方向 |
|------|------|----------------|----------|
| G-4 | `pkg/channels/qq/qq.go` | 去重映射满容量时 O(n) 扫描驱逐最旧项 | 改用带过期时间的环形/时间轮结构，注意并发与内存上限 |
| G-5 | `pkg/channels/qq/qq.go` | `recordChatState` 满容量时同样 O(n) 驱逐 | 与 G-4 共用有界缓存实现 |
| G-6 | `pkg/channels/matrix/matrix.go` | `sentEvents` 达 2048 时整体清空，仅影响 `bot-only` 快速路径，回退会查询 homeserver | 如需平滑淘汰可改 LRU，收益有限 |
| G-10 | `pkg/channels/weixin/quota.go` | 出站队列满时随机删除一个 chat 的队列，不是 LRU | 记录最近入队时间并驱逐最旧 chat |

### 2.4 Agent 与可观测性

| 条目 | 位置 | 当前状态与原因 | 后续方向 |
|------|------|----------------|----------|
| A-1 | `pkg/heartbeat/service.go` | `logf` 每次调用打开/关闭文件，当前心跳频率下开销可接受 | 复用长期文件句柄或改为统一 logger，需要处理轮转与并发 |
| F-6 | `web/frontend/src/hooks/use-gateway-logs.ts` | 轮询错误有意静默，避免后台标签页反复报错 | 若需可观测性，可改为节流提示或状态标记 |

### 2.5 基础设施与跨领域

| 条目 | 位置 | 当前状态与原因 | 后续方向 |
|------|------|----------------|----------|
| I-5 | `.github/workflows/create_dmg.yml` | macOS DMG 使用 ad-hoc 签名，无 Developer ID / 公证 | 需要 Apple 开发者证书与 CI 密钥，属于发布基础设施独立工作 |
| I-11 | `pkg/skills/installer.go` | 技能包下载无来源签名校验 | 需要定义技能包签名格式与信任根，涉及供应链设计 |
| X-1 | `pkg/channels/deltachat/rpc.go` | `exec.Command` 未绑定 context，已有 Kill() 兜底 | 改用 `exec.CommandContext` 需核对调用生命周期 |
| X-2 | `pkg/agent/hook_process.go` | `exec.Command` 未绑定 context，已有 Close 超时 Kill 兜底 | 同上，注意不能提前杀死正常长任务 |
| X-7 | `web/backend/api/update.go` | 多处 `_ = json.NewEncoder(w).Encode(...)` 忽略编码错误 | 统一响应写入辅助函数并记录写失败 |

## 3. 约束与验证说明

- 本轮不改变主库 Schema v4、配置 Schema v3，不新增迁移链，不恢复 SILK 出站。
- 未处理条目均不在本次审计 Major 范围内；涉及公共 API 签名、认证/鉴权、核心调度或供应链的修改需单独授权与回滚方案。
- 已修复条目均通过对应包测试；前端虚拟化通过 `pnpm run test`、`pnpm run lint`、`pnpm run format`、`pnpm run build`；I-12 通过 `pkg/health` 与 `web/backend/api` 测试及 `golangci-lint --new-from-rev=v1.2.6`。
- 后续处理未处理条目时，应补充对应单测/回归测试，并按 AGENTS §2.3 执行受影响包验证与文档同步。
