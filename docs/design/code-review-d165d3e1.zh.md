# PicoClaw 代码审查报告 · `d165d3e1`

**结论：不建议按此基线发布，先修 P1 再复审。** 本次记录 66 项：P1 22 项（发布阻断），P2 36 项（需排期的功能、可靠性或条件性安全缺陷），P3 8 项（较低影响的隐私、性能、兼容或文档缺陷）。最优先保全遗忘义务、备份/还原与实际投递结果；并行收紧入站身份、Dashboard 认证和外送授权。条目的成立条件不代表默认部署都会触发；以下为静态证据，整改验收目标不等于已执行的回归。

**基线：** 本地 `main` 与本地 `origin/main` 均为 `d165d3e17d9c94b20cb76e1606cf30099fb7f1ad`（`v1.1.3-4-gd165d3e1`，未联网核对远端）。审查前无已跟踪或暂存改动，唯一未跟踪文件为本报告。证据行号固定在该提交；路径是本次审查环境中的源码导航，不是运行配置或可移植数据定位。全树盘点与八分片风险审阅的深度、实跑结果和未覆盖项见文末。

**复审更新（2026-12-14）：** 已按同一基线 `d165d3e1` 逐项对照当前源码复核全部 66 项，复审结论、需修正表述的条目及逐项可执行整改方案见文末「代码核实复审与整改方案（2026-12-14）」。复审为只读静态源码核对，未改动业务代码、未运行测试。

## P1｜修复后复审

1. **MEM-01｜遗忘清理把“无法核验”记成“已确认不存在”。** [清理前先写 `running`](</home/zemi/MyDev/picoclaw/pkg/memstore/cleanup.go#L374-L387>)；如果进程在删除前中断，后续[归并逻辑](</home/zemi/MyDev/picoclaw/pkg/memstore/cleanup.go#L253-L261>)仍会把 `running` 加 `root_no_match` 提升为 `verified_absent`，但[后端只证实根指纹不再匹配](</home/zemi/MyDev/picoclaw/pkg/memory/cleaner.go#L105-L115>)。副本可能仍在，恢复门禁却失去未决义务。
   **整改与回归：** 没有独立缺失证明时保持不可核验、阻塞结案；修正[现有回归的预期](</home/zemi/MyDev/picoclaw/pkg/memstore/recovery_test.go#L285-L311>)，覆盖删除前中断及真正可证明缺失两种结果。
2. **MEM-02｜整机还原可能漏查归档里的旧遗忘账本。** [新旧账本的比较](</home/zemi/MyDev/picoclaw/pkg/statebackup/restore.go#L293-L325>)用当前库的相对目录查两侧，找不到归档账本就跳过；[安装后检查](</home/zemi/MyDev/picoclaw/pkg/statebackup/restore.go#L190-L225>)按归档配置验证恢复后的库。如果同一安装的主库和账本在新旧配置中的相对目录不同，且归档落后于当前账本，旧归档可能恢复已遗忘的内容。
   **整改与回归：** 按两侧各自的配置解析账本并验证身份和水位；无法比较时拒绝常规还原，另定义显式灾备流程。扩展[同路径用例](</home/zemi/MyDev/picoclaw/pkg/statebackup/full_test.go#L263-L309>)，断言异路径陈旧归档在任何替换前就被拒绝。
3. **MSG-01｜出站重放与主动文本投递把发送失败当成功。** [同步渠道发送](</home/zemi/MyDev/picoclaw/pkg/channels/manager.go#L2129-L2141>)不传播每段[发送终态](</home/zemi/MyDev/picoclaw/pkg/channels/manager.go#L1622-L1692>)；[重放队列](</home/zemi/MyDev/picoclaw/pkg/agent/outbound_outbox.go#L112-L118>)把 `nil` 当成功并删记录，而[失败回调](</home/zemi/MyDev/picoclaw/pkg/agent/agent_inject.go#L25-L33>)不再将重放项入队。对于已有目标和 worker 的主动文本，Gateway [注入同一发送器](</home/zemi/MyDev/picoclaw/pkg/gateway/gateway.go#L563-L578>)，[服务](</home/zemi/MyDev/picoclaw/pkg/proactive/service.go#L187-L206>)和 [HTTP 回执](</home/zemi/MyDev/picoclaw/pkg/proactive/http.go#L97-L112>)可误报 `sent`；不等于媒体也吞错。
   **整改与回归：** 传播确认成功、确定失败、部分成功和结果不明及可用的 ID，只有确认成功才清除；用真实 Manager 和桩渠道验证终止/重试耗尽后记录保留、恢复投递后清除，并验证主动投递不把失败、不确定或部分成功回执为全量 `sent`。
4. **CFG-01｜保存无关设置会覆盖自定义会话维度。** [自定义维度没有对应预设时，`dm_scope` 保持为空](</home/zemi/MyDev/picoclaw/pkg/config/config.go#L511-L529>)，但[表单回落到 `per-channel-peer`](</home/zemi/MyDev/picoclaw/web/frontend/src/components/config/form-model.ts#L397>)并[随核心设置提交](</home/zemi/MyDev/picoclaw/web/frontend/src/components/config/config-page.tsx#L590-L614>)；后端随后[移除旧维度后重建](</home/zemi/MyDev/picoclaw/web/backend/api/config.go#L168-L202>)。重启后，会话键可能变化，原有话题隔离或历史关联可能丢失。
   **整改与回归：** 明确显示自定义状态，仅在主动切换时提交预设；验证只改无关设置时 `chat/topic` 维度和路由不变，主动切换时才重建。
5. **MOD-01｜模型流未完整结束却被当作成功。** [OpenAI 兼容解析器](</home/zemi/MyDev/picoclaw/pkg/providers/openai_compat/provider.go#L755-L838>)遇到 EOF 且既未看到 `[DONE]` 也未看到 `finish_reason` 时，仍返回成功并补 `stop`；[Gemini](</home/zemi/MyDev/picoclaw/pkg/providers/httpapi/gemini_provider.go#L534-L551>)也在读环结束后[合并工具调用并返回](</home/zemi/MyDev/picoclaw/pkg/providers/httpapi/gemini_provider.go#L600-L641>)。[Agent](</home/zemi/MyDev/picoclaw/pkg/agent/pipeline_llm.go#L645-L675>)可能把截断文本当最终答复，或把已收集的工具调用送入执行流程。
   **整改与回归：** 分协议确认完成信号，缺失时返回流中断错误；保留已对用户输出后不自动重试的保护。桩服务断言未完成的流不执行工具、正常结束不受影响；同一合同覆盖 Anthropic/Bedrock SDK 流，暂不认定 SDK 有同样缺陷。

6. **MEM-03｜账本无法比较或身份不同，常规还原仍可能放行。** [整机检查](</home/zemi/MyDev/picoclaw/pkg/statebackup/restore.go#L317-L354>)没有可靠处理活动账本或条目计数读失败，[单库检查](</home/zemi/MyDev/picoclaw/pkg/memstore/backup.go#L765-L828>)明确放行活动账本缺失/打不开；同身份比较只有 UUID、最高序号和 pending 数量，不核对 KeyID 与逐项义务；异身份以主库零条目为依据，遗忘到零并非空白安装。即使路径相同，也可能装回曾删除的内容。**整改与回归：** 常规恢复核验 UUID、KeyID 和义务集合，保留最新有效账本；无法证明时在替换前拒绝，另设隔离且明确授权的灾备流程。验证缺失、损坏、已遗忘到零、身份不符、同水位但义务不齐均不得静默替换，真正未初始化的目标仍可迁入。

7. **MEM-04｜在线记忆备份的主库和账本不是同一个逻辑时点。** [记忆备份分别快照两库](</home/zemi/MyDev/picoclaw/pkg/memstore/backup.go#L225-L268>)。若[删除、入队和 `MarkApplied`](</home/zemi/MyDev/picoclaw/pkg/memstore/governance.go#L341-L386>)在两次快照之间完成，归档可能保留旧条目且无清理任务，却携带 `applied` 账本。[启动恢复只推进 pending](</home/zemi/MyDev/picoclaw/pkg/memstore/recovery.go#L37-L47>)，[健康汇总](</home/zemi/MyDev/picoclaw/pkg/memstore/recovery.go#L88-L125>)不能证明该 `applied` 义务已经落实在旧主库。整机备份的逐文件热快照也须验证此合同，本次未动态确认。**整改与回归：** 两类归档使用共同的快照写屏障与可验证的配对证明；恢复前隔离校验所有相关义务，即使账本已应用也不能免验。在临时双库验证快照不同代时保持未就绪且旧内容不进入普通检索。

8. **MEM-05｜备份、还原与 Gateway 没有共用可靠的资源互斥。** [整机锁](</home/zemi/MyDev/picoclaw/pkg/statebackup/archive.go#L31-L41>)与[单库锁](</home/zemi/MyDev/picoclaw/pkg/memstore/backup.go#L204-L231>)不在同一目录；[整机应用另取单库锁](</home/zemi/MyDev/picoclaw/pkg/statebackup/restore.go#L164-L171>)，但[替换](</home/zemi/MyDev/picoclaw/pkg/statebackup/restore.go#L386-L434>)可移动包含锁的 workspace；[Gateway 启动](</home/zemi/MyDev/picoclaw/pkg/gateway/gateway.go#L185-L215>)依赖[非跨进程原子占用的 PID 文件](</home/zemi/MyDev/picoclaw/pkg/pid/pidfile.go#L51-L79>)。并发启动、备份或应用还原时，事先查看 PID 不能证明替换期间无人持有旧库。影响为快照不一致、文件被占用或进程继续使用旧状态，未断言实际损坏。**整改与回归：** 在不会被替换的目录按规范化资源建立统一的跨进程锁，约束 Gateway 整个持库期、快照和离线替换；PID 只用于诊断。用临时目录验证双进程、不同监听地址、别名路径、跨文件系统拒绝或受支持语义，以及异常退出后安全重试。

9. **MEM-06｜整机回滚未按原路径恢复自定义安装。** [移动旧安装](</home/zemi/MyDev/picoclaw/pkg/statebackup/restore.go#L417-L434>)按相对路径或外部路径末段存放，[回滚](</home/zemi/MyDev/picoclaw/pkg/statebackup/restore.go#L552-L607>)清理已安装目标后按固定名字恢复。自定义 workspace 或配置路径遇到后续安装失败时，原件可能留在回滚目录但未回到原位，且未被视为回滚失败。**整改与回归：** 替换前验证路径重叠、目标和可恢复性；记录每次成功移动的原路径与归档位置，逆序撤销并核验。临时自定义目录逐阶段模拟 I/O 失败，要求原路径和内容恢复或显式进入保全状态，不能虚报成功。

10. **MSG-02｜已确认排队的入站消息可在写盘或恢复失败时丢失。** [忙队列](</home/zemi/MyDev/picoclaw/pkg/agent/busy_queue.go#L53-L93>)写盘失败仍可返回成功；[启动重放](</home/zemi/MyDev/picoclaw/pkg/agent/busy_queue.go#L206-L235>)发布失败后仍整体清空，[在线释放](</home/zemi/MyDev/picoclaw/pkg/agent/busy_queue.go#L238-L267>)则先删后发布；[启动消费](</home/zemi/MyDev/picoclaw/pkg/agent/agent.go#L172-L244>)可与恢复并行。影响是入站永久损失，不同于 MSG-01 的出站账。**整改与回归：** 持久化后才确认，逐条用稳定 ID 领取和确认，失败保留且消费者可去重；覆盖写盘失败、发布失败、重启和旧快照外的新消息不被清除。

11. **AUTH-01｜Dashboard 首设缺少管理员授权和原子保护。** [Launcher 镜像](</home/zemi/MyDev/picoclaw/docker/Dockerfile.launcher#L64-L65>)与 [MaixCam 安装器](</home/zemi/MyDev/picoclaw/site/static/scripts/maixcam/install_picoclaw.py#L181-L199>)默认公开监听，[Compose 端口](</home/zemi/MyDev/picoclaw/docker/docker-compose.yml#L55-L64>)未限宿主回环；[未初始化的首设](</home/zemi/MyDev/picoclaw/web/backend/api/auth.go#L247-L290>)无需会话。前提是运行该实现、密码库新建或重置、未配有效入口限制且网络可达；未经授权者可能先取得管理权限。此外检查空库与[保存](</home/zemi/MyDev/picoclaw/web/backend/api/auth.go#L316-L323>)分离，[SQLite 写入](</home/zemi/MyDev/picoclaw/web/backend/dashboardauth/store.go#L56-L77>)使用[覆盖式 upsert](</home/zemi/MyDev/picoclaw/web/backend/dashboardauth/sql.go#L19-L21>)，[配置文件写入](</home/zemi/MyDev/picoclaw/web/backend/launcherconfig/password_store.go#L56-L65>)也可替换已有密码，并发初始化可相互覆盖。**整改与回归：** 默认限制到回环，远程首设须验证由本机交付的一次性凭据；两种存储都做原子的仅空状态初始化。覆盖新卷、重置、非回环未授权拒绝、合法初始化和并发最多成功一次，不对线上镜像状态作推断。

12. **AUTH-02｜Dashboard 会话不能由服务端单独注销或改密吊销。** [启动生成共享 cookie 值](</home/zemi/MyDev/picoclaw/web/backend/main.go#L622>)，[中间件比较共享值](</home/zemi/MyDev/picoclaw/web/backend/middleware/launcher_dashboard_auth.go#L290-L296>)；[登出](</home/zemi/MyDev/picoclaw/web/backend/api/auth.go#L217-L226>)只清客户端，[设置密码与 cookie](</home/zemi/MyDev/picoclaw/web/backend/api/auth.go#L316-L323>)不撤销旧值，浏览器过期时间不等于服务端过期。若既有会话值失去控制，可在当前 Launcher 进程内继续有效。**整改与回归：** 每次登录独立令牌，由服务端执行过期和吊销；登出只撤当次、改密撤旧会话，验证仍在线的其他会话、服务端时钟与重启语义。

13. **AUTH-03｜Dashboard 自更新未绑定可信发布者。** [更新 API](</home/zemi/MyDev/picoclaw/web/backend/api/update.go#L15-L45>)让已登录调用方选择来源与二进制成员；[链接处理](</home/zemi/MyDev/picoclaw/pkg/updater/updater.go#L389-L415>)不绑定官方仓库，[远端元数据给出 URL 与摘要](</home/zemi/MyDev/picoclaw/pkg/updater/updater.go#L328-L365>)，替换前[未验发布者签名](</home/zemi/MyDev/picoclaw/pkg/updater/updater.go#L94-L113>)。前提是具备 Dashboard 会话且宿主程序可写，被替换内容将在重启后运行；这不是匿名入口。**整改与回归：** Web 只选本应用官方渠道/版本及固定目标，校验受信签名、严格摘要、平台和架构；CLI 自定义来源单独授权。任何来源、签名、摘要或目标不符均不得替换旧程序，合法签名版本可升级。

14. **CH-01｜企业微信自建应用在回调认证前接受明文消息。** [回调](</home/zemi/MyDev/picoclaw/pkg/channels/wecomapp/webhook.go#L109-L161>)的明文分支先确认并分发，未经过签名、解密与 CorpID 验证；[发送者取自报文并进入直接会话](</home/zemi/MyDev/picoclaw/pkg/channels/wecomapp/webhook.go#L197-L207>)，[渠道白名单](</home/zemi/MyDev/picoclaw/pkg/channels/base.go#L250-L287>)不能证明来源。启用并开放回调的实例会把未经认证的消息交给 Agent，可能触发企业应用回复；不推断额外工具权限。**整改与回归：** 强制完成协议验证及授权再接收和触发副作用；桩总线验证只有签名、解密、企业身份和来源权限均合法的请求才产生入站。

15. **CH-02｜MaixCam 无设备身份，回复默认广播。** [连接与消息处理](</home/zemi/MyDev/picoclaw/pkg/channels/maixcam/maixcam.go#L166-L211>)没有设备鉴别，[会话与发送](</home/zemi/MyDev/picoclaw/pkg/channels/maixcam/maixcam.go#L245-L290>)使用共享身份和广播。仅在渠道启用且端口可达时成立；多个连接可混用对话或收到对方回复。**整改与回归：** 绑定经过认证的逐设备身份，白名单与会话键使用同一身份，定向投递。验证双设备隔离、未认证/不在白名单设备始终不收不发。

16. **CH-03｜MQTT 的 TLS 跳过对端验证。** [客户端 TLS 配置](</home/zemi/MyDev/picoclaw/pkg/channels/mqtt/mqtt.go#L76-L88>)关闭正常证书验证。启用相关 TLS 模式且网络不可信时，无法保证连接到预期 Broker，凭据和消息可能失去保密性。**整改与回归：** 默认同时验证链和主机名，支持显式自定义 CA；验证受信自签 CA 可用，而未受信、过期或名称不匹配均拒绝，不自动降级。

17. **CH-04｜同名渠道热更新可能注销新的出站 worker。** [变更分类](</home/zemi/MyDev/picoclaw/pkg/channels/manager_channel.go#L156-L165>)把同名变化列为新增和移除；[替换流程](</home/zemi/MyDev/picoclaw/pkg/channels/manager.go#L2045-L2102>)先安装、再按名注销旧项，会删掉新 worker；[出站](</home/zemi/MyDev/picoclaw/pkg/channels/manager.go#L1724-L1740>)缺 worker 时无法投递。前提为同名运行实例应用变更而非冷启动。**整改与回归：** 按实例代际交换发送路由，仅注销旧一代；验证替换中及之后文本、媒体都可投递，候选启动失败回到旧代。

18. **REL-01｜高权限发布步骤把手动输入混入 shell 源码。** [创建标签](</home/zemi/MyDev/picoclaw/.github/workflows/create-tag.yml#L29-L59>)、[正式发布](</home/zemi/MyDev/picoclaw/.github/workflows/release.yml#L106-L127>)和 [TOS 上传](</home/zemi/MyDev/picoclaw/.github/workflows/upload-tos.yml#L22-L49>)未把参数与脚本源码分离。前提是拥有 dispatch 或控制上游传参，不是匿名入口；边界失守会影响标签、发布或对象存储权限。**整改与回归：** 经环境传参并严格验证版本、提交类型/来源与已验 SHA；最小权限和受保护环境按阶段授予。验收拒绝无效引用、未批准提交或不可发布版本，且无标签/上传副作用。

19. **REL-02｜草稿和预发行状态在创建发布后才应用。** [GoReleaser](</home/zemi/MyDev/picoclaw/.goreleaser.yaml#L167-L175>)先创建，[工作流](</home/zemi/MyDev/picoclaw/.github/workflows/release.yml#L151-L194>)再编辑状态和中文说明。勾选草稿/预发行时，发布可能先公开甚至被稳定入口选中，后续失败可留下错误状态。**整改与回归：** 首次创建就应用目标状态，或从草稿校验制品后再有条件变更状态；验证取消、失败和普通标签预发行不公开为 stable，也不改稳定 `latest`。

20. **PRO-01｜主动投递目的地撤销不对运行中的 Gateway 生效。** [Launcher 每次打开 registry 并修改](</home/zemi/MyDev/picoclaw/web/backend/api/proactive.go#L75-L156>)，[Gateway 启动时另建内存实例](</home/zemi/MyDev/picoclaw/pkg/gateway/gateway.go#L556-L586>)，[发送服务读其内存目标](</home/zemi/MyDev/picoclaw/pkg/proactive/service.go#L147-L179>)；[多实例以各自快照重写文件](</home/zemi/MyDev/picoclaw/pkg/proactive/registry.go#L156-L227>)也可能丢更新。启用主动投递且有旧绑定时，页面删除/修改成功后新投递仍可能去旧目的地。**整改与回归：** 由运行端统一管理绑定，或使用持久代际且发送前读取最新批准；验证撤销提交后不再接受投递，新建即时可见，并发更新不复活已撤销记录。

21. **PRO-02｜心跳的合成身份可能把历史目的地误判为私聊。** [心跳分别取主动候选与最近渠道地址](</home/zemi/MyDev/picoclaw/pkg/heartbeat/service.go#L194-L228>)；[合成消息](</home/zemi/MyDev/picoclaw/pkg/agent/agent_message.go#L100-L123>)将带地址的心跳硬标为 `direct`，[最近会话写回](</home/zemi/MyDev/picoclaw/pkg/agent/agent.go#L603-L625>)没有排除心跳，[主动候选筛选](</home/zemi/MyDev/picoclaw/pkg/agent/proactive_recall.go#L384-L407>)对未知种类未故障关闭。`NoHistory` 不是受众门禁，合成受众仍可影响记忆装配。正常自动回复路径会压制输出（见 PRO-03），但有真实目标且显式发送工具获准时，[消息工具](</home/zemi/MyDev/picoclaw/pkg/tools/integration/message.go#L198-L248>)可采用合成上下文；不等于已观察到群聊泄露。**整改与回归：** 地址、受众、域、授权和配置代次来自同一可信快照；心跳不写回最近真实入站；未知/公开/共享目的地失败关闭，所有发送入口共享复核、限频和审计。验证合成身份不扩大记忆访问及投递受众，批准的私有目标正常。

22. **MEM-07｜结构校验失败仍可能报告还原已应用。** [恢复健康评估](</home/zemi/MyDev/picoclaw/pkg/statebackup/restore.go#L516-L549>)可返回账本或域未就绪的对象，[整机结束分支](</home/zemi/MyDev/picoclaw/pkg/statebackup/restore.go#L221-L245>)仍清申请、记 `Applied`；[单库结束路径](</home/zemi/MyDev/picoclaw/pkg/memstore/backup.go#L571-L655>)也需区分安装成功与可用。前提是恢复后打开/评估得到结构错误而非立即返回 I/O 错误。**整改与回归：** 结构错误按 MEM-06 回滚并保留诊断；结构完好但存在可追踪的清理义务时明确保持未就绪，不能机械丢弃新账本。验证损坏结构不报成功，正常待补偿可查且不会开放普通检索。

## P2｜纳入后续修复

以下按子系统排列；每行是一条独立整改项。共享修复点不重复计数。

| 编号与问题 | 成立条件、影响及证据 | 修法与验收目标 |
| --- | --- | --- |
| **MEM-08｜过期清理租约仍可提交** | [过期任务可重领](</home/zemi/MyDev/picoclaw/pkg/memstore/jobs.go#L107-L150>)，[终态写入](</home/zemi/MyDev/picoclaw/pkg/memstore/jobs.go#L154-L209>)与[回执更新](</home/zemi/MyDev/picoclaw/pkg/memstore/ledger.go#L613-L621>)未绑定领取代次；迟到的执行者可覆盖新尝试。 | 逐次领取令牌、续租和提交围栏；可控时钟验证重领后旧终态和旧回执均不能覆盖。 |
| **MEM-09｜整机归档无累计展开预算** | [校验会完整解压](</home/zemi/MyDev/picoclaw/pkg/statebackup/archive.go#L376-L393>)，[解包](</home/zemi/MyDev/picoclaw/pkg/statebackup/archive.go#L424-L521>)仅有单条目/清单上限。操作员验证或应用异常归档可能耗尽临时磁盘或内存，未确认匿名上传入口。 | 限实际展开字节、条目及路径元数据、配置大小，清单双向校验；在替换前拒绝且清临时产物。 |
| **MSG-03｜停机不保证已入队消息得到处理** | [先取消再关队列并等待](</home/zemi/MyDev/picoclaw/pkg/channels/manager.go#L1436-L1478>)，[worker 共用上下文](</home/zemi/MyDev/picoclaw/pkg/channels/manager.go#L1302-L1305>)；停机时队列中的文本或媒体可能未投递。 | 先停止接单，再用独立限时上下文排空；未确认项写入待投或明确记失败/不确定，验收每项有可核对终态。 |
| **MSG-04｜QQ 多附件部分成功后重发整条** | [QQ 发送](</home/zemi/MyDev/picoclaw/pkg/channels/qq/qq.go#L605-L634>)丢已成功进度，[Manager](</home/zemi/MyDev/picoclaw/pkg/channels/manager.go#L1840-L1856>)对后续临时失败重试整条，导致重复。 | 按附件确认，用已确认 ID 去重；桩验证只重试未完成附件，不确定结果另列。 |
| **PRO-03｜心跳普通答复被静默，主动候选结算不可靠** | [Gateway 默认包装成功结果为 Silent](</home/zemi/MyDev/picoclaw/pkg/gateway/gateway.go#L1020-L1034>)，[心跳服务](</home/zemi/MyDev/picoclaw/pkg/heartbeat/service.go#L259-L279>)因此跳过非 `HEARTBEAT_OK` 普通答复；[候选结算](</home/zemi/MyDev/picoclaw/pkg/agent/proactive_recall.go#L296-L308>)可把未投递记为取消，[到期承诺](</home/zemi/MyDev/picoclaw/pkg/agent/proactive_recall.go#L125-L142>)随后被固定去重键挡住。另有[出站发布](</home/zemi/MyDev/picoclaw/pkg/heartbeat/service.go#L404-L426>)忽略总线错误。 | 先修 PRO-02 再开放答复；区分无需发送、已确认、失败与不确定。失败保留受限重试资格；合法私有心跳刚好投递一次，公开及未授权目标无发送。 |
| **PRO-04｜主动投递/会话镜像的停用不会热生效** | [启动时构建](</home/zemi/MyDev/picoclaw/pkg/gateway/gateway.go#L556-L632>)，[服务重载](</home/zemi/MyDev/picoclaw/pkg/gateway/gateway.go#L796-L906>)不重建；[HTTP](</home/zemi/MyDev/picoclaw/pkg/proactive/http.go#L117-L125>)和[镜像](</home/zemi/MyDev/picoclaw/pkg/proactive/sessionsync.go#L43-L56>)持有旧值。已开启并有凭据/绑定时，用户关闭后可能继续沿旧许可运行；非匿名可用。 | 让授权代次原子更新，或明确要求重启、不显示已生效；验收关闭后 HTTP 不接受新发送，已绑定会话不再镜像。 |
| **PRO-05｜Evolution 冷路径未检查独立接收方** | 仅启用 Evolution 且有可评估成功回合时，[桥接器](</home/zemi/MyDev/picoclaw/pkg/agent/evolution_bridge.go#L37-L65>)给多个 Agent 绑定进程默认 Provider，[观察与记录](</home/zemi/MyDev/picoclaw/pkg/agent/evolution_bridge.go#L189-L229>)、[冷路径](</home/zemi/MyDev/picoclaw/pkg/evolution/runtime.go#L531-L559>)和[成功判定](</home/zemi/MyDev/picoclaw/pkg/evolution/success_judge.go#L66-L97>)可把回合文本片段发给不同于命名 Agent 的聊天接收方。不是全量历史外发。 | 为用途/接收方单独授权并逐次检查模型；私密或缺来源标记的证据本地最小化或不评估。双 Provider 桩验证未授权端零请求。 |
| **MOD-02｜跨来源重定向可携带敏感自定义头** | 有敏感头且上游发生跨来源跳转时，[MCP transport](</home/zemi/MyDev/picoclaw/pkg/mcp/manager.go#L47-L61>)重加配置头；[Anthropic](</home/zemi/MyDev/picoclaw/pkg/providers/anthropic_messages/provider.go#L54-L67>)、[Gemini](</home/zemi/MyDev/picoclaw/pkg/providers/httpapi/gemini_provider.go#L152-L165>)的自有头不受标准敏感头规则充分保护。没有证明聊天用户能指定目标。 | 凭据仅绑定初始协议/主机/端口，默认拒绝跨来源或降级；流式和非流式、多跳及 transport 注入均不得向第二来源发送凭据。 |
| **MOD-03｜父请求超时污染模型冷却** | [fallback](</home/zemi/MyDev/picoclaw/pkg/providers/fallback.go#L221-L267>)只短路 `Canceled`，[分类器](</home/zemi/MyDev/picoclaw/pkg/providers/error_classifier.go#L171-L178>)把父 deadline 记为超时，后续请求可能跳过健康模型。 | 调用前后检查父 `ctx.Err()`；父超时不计冷却，父仍有效时的上游真实超时仍可按策略计入。 |
| **MOD-04｜MCP 关闭与调用登记竞态** | [准入](</home/zemi/MyDev/picoclaw/pkg/mcp/manager.go#L517-L527>)检查 closed 后才登记，[Close](</home/zemi/MyDev/picoclaw/pkg/mcp/manager.go#L666-L689>)可提前经过等待；无截止时间的调用也可能拖住关闭。 | 同锁禁入和登记，定义取消/最大等待；可控并发验收关闭后拒绝新调用且不遗留调用。 |
| **MED-01｜图片完整解码前不限制像素** | [工具限源文件字节](</home/zemi/MyDev/picoclaw/pkg/tools/fs/load_image.go#L116-L145>)，[缩放处理](</home/zemi/MyDev/picoclaw/pkg/media/image_policy.go#L17-L35>)先完整解码，[累计预算](</home/zemi/MyDev/picoclaw/pkg/agent/agent_media.go#L161-L195>)更晚；启用图片输入时可耗尽内存。 | 先安全检查尺寸/像素及累计预算；超限不得退回原图，验证边界尺寸正常、超限不分配完整图像。 |
| **MED-02｜ASR 音频、并发和转录日志缺少约束** | [Discord 已加入语音且发送者获准](</home/zemi/MyDev/picoclaw/pkg/channels/discord/voice.go#L264-L305>)后，[ASR](</home/zemi/MyDev/picoclaw/pkg/audio/asr/agent.go#L114-L198>)持续写文件、分段各自启 worker，长会话可使磁盘和并发增长；[Info 日志](</home/zemi/MyDev/picoclaw/pkg/audio/asr/agent.go#L209>)还记录转录正文。 | 分段字节/时长上限、固定 worker 与有界队列、默认不记录转录正文；桩音频验预算、断开清理、正常分段仍可用。 |
| **MED-03｜TTS 以文件前缀代替真正的 MP3 校验** | MiMo、Qwen、Voice Studio 使用[同一前缀识别](</home/zemi/MyDev/picoclaw/pkg/audio/tts/mimo_tts.go#L354-L364>)；格式异常仍可能被缓存并标发送成功。 | 校验完整帧及兼容的 CBR/VBR 标签；坏音频不入库不投递，不加隐式转码或 SILK。 |
| **MED-04｜媒体 TTL 可删除刚登记引用的文件** | [登记前 Stat](</home/zemi/MyDev/picoclaw/pkg/media/store.go#L128-L157>)、[释放](</home/zemi/MyDev/picoclaw/pkg/media/store.go#L190-L215>)和[清理](</home/zemi/MyDev/picoclaw/pkg/media/store.go#L240-L269>)对同一路径的校验、索引与 unlink 不同序；同路径重登时新引用可指向已删文件。 | 规范化路径，串行登记和删除；验证并发交错中成功登记引用仍可读，同时保留回收行为。 |
| **MED-05｜TTS 二次下载缺少网络目的地约束** | 已配置 Qwen/Voice Studio 且响应返回音频 URL 时，[下载器](</home/zemi/MyDev/picoclaw/pkg/audio/tts/qwen_tts.go#L199-L246>)限协议、大小、时间但不验证实际目的地址；[Voice Studio](</home/zemi/MyDev/picoclaw/pkg/audio/tts/voice_studio.go#L176-L203>)复用。未见传播认证头。 | 复用[网络目的地守卫](</home/zemi/MyDev/picoclaw/pkg/utils/http_guard.go#L76-L176>)检查初始/跳转/实际拨号，私网自托管须显式授权；拒绝未经授权目的地，合法音频仍能下载。 |
| **CH-05｜USB 通知可向最近群聊显示序列号** | 默认关闭；启用后，[最近会话](</home/zemi/MyDev/picoclaw/pkg/agent/agent.go#L603-L625>)可来自群聊，[通知](</home/zemi/MyDev/picoclaw/pkg/devices/service.go#L117-L136>)不复核目的地，[事件格式](</home/zemi/MyDev/picoclaw/pkg/devices/events/events.go#L47-L55>)包含序列号。 | 仅用显式批准的私有目的地，默认脱敏；验证群聊、无配置、不明确受众不投递，日志也不记录原值。 |
| **CH-06｜别名渠道仅换凭据时漏热更新** | [指纹](</home/zemi/MyDev/picoclaw/pkg/channels/manager_channel.go#L26-L56>)按实例名识别秘密类型，[普通序列化](</home/zemi/MyDev/picoclaw/pkg/config/config_channel.go#L313-L331>)不包含隐藏凭据；运行中的别名可能继续用旧令牌。 | 按声明类型和密钥变更代际生成指纹，不泄露密钥；验证标准名、别名、同类多实例仅换凭据都触发正确更新。 |
| **CH-07｜Email 发件白名单缺本地可信来源绑定** | [解析](</home/zemi/MyDev/picoclaw/pkg/channels/email/parse.go#L45-L67>)与[路由](</home/zemi/MyDev/picoclaw/pkg/channels/email/email.go#L217-L250>)信任 `From`；仅在邮件上游未强制验证并绑定地址时成立，未断言所有部署都受影响。 | 只采信可信入口已验证发件人，缺证不进入受信会话；验证同一显示地址的未验证邮件不会触发私聊。 |
| **CH-08｜LINE 被误认支持实际图片/语音** | [运行准入](</home/zemi/MyDev/picoclaw/pkg/agent/agent_init.go#L577-L634>)按通用接口，[LINE](</home/zemi/MyDev/picoclaw/pkg/channels/line/line.go#L509-L541>)实际只发文本占位；可耗费图片下载/语音额度，语音需要用途开关及 Provider。 | UI 和宿主共享逐媒体能力，在外部调用前拒绝占位渠道；验收该渠道无下载/合成调用，真实媒体渠道正常。 |
| **CFG-02｜停用 MCP 可编辑但保存丢草稿** | 全局开启时，[远端头](</home/zemi/MyDev/picoclaw/web/frontend/src/components/config/config-sections.tsx#L815-L831>)、[stdio 环境变量](</home/zemi/MyDev/picoclaw/web/frontend/src/components/config/config-sections.tsx#L884-L900>)能改，[提交头](</home/zemi/MyDev/picoclaw/web/frontend/src/components/config/config-page.tsx#L513-L521>)与[提交 env](</home/zemi/MyDev/picoclaw/web/frontend/src/components/config/config-page.tsx#L549-L557>)却用旧值。 | 将编辑持久化与启用校验分离；验证停用时增删键、保存重读一致且不启动。 |
| **CFG-03｜清空温度不会恢复默认** | [UI 承诺默认](</home/zemi/MyDev/picoclaw/web/frontend/src/i18n/locales/zh.json#L967-L969>)；[空值](</home/zemi/MyDev/picoclaw/web/frontend/src/components/config/config-page.tsx#L334-L345>)被序列化省略，已有温度不变。 | 显式清空用[既有 `null` 删除语义](</home/zemi/MyDev/picoclaw/web/backend/api/config.go#L496-L505>)；验证重读为空且显式 `0` 保留。 |
| **CFG-04｜工具、渠道和语音保存可能互相覆盖** | [工具配置读写](</home/zemi/MyDev/picoclaw/web/backend/api/tools.go#L305-L349>)未共用[渠道配置锁](</home/zemi/MyDev/picoclaw/web/backend/api/channels.go#L168-L223>)；[JSON 与安全文件分写](</home/zemi/MyDev/picoclaw/pkg/config/config.go#L2439-L2467>)也允许部分失败。并行保存可能丢另一页的配置，或使元数据与秘密代次不一致。 | 所有写入口统一锁/版本比较并定义两文件的提交与失败恢复；并发或故障测试不得静默丢编辑或错配凭据。 |
| **CFG-05｜重载可能漏掉最终配置代** | 默认不启用的 watcher [推进 mtime/size 后尝试投递](</home/zemi/MyDev/picoclaw/pkg/gateway/gateway.go#L302-L327>)，[处理器](</home/zemi/MyDev/picoclaw/pkg/gateway/gateway.go#L908-L958>)和单槽在突发/手动并发时可丢更新，单改安全文件也不被观察。 | 以合成配置代次做 latest-wins，成功应用才确认；连改、凭据轮换及手动重载冲突后最终有效代必须生效或明确报错。 |
| **CFG-06｜重载中途失败可保留半套新服务** | [切换顺序](</home/zemi/MyDev/picoclaw/pkg/gateway/gateway.go#L743-L781>)先更新 Agent/Provider，[辅助服务](</home/zemi/MyDev/picoclaw/pkg/gateway/gateway.go#L815-L864>)随后逐项启动，无统一回滚；[渠道失败](</home/zemi/MyDev/picoclaw/pkg/channels/manager.go#L2019-L2037>)也可能仅日志。 | 先验证/启动候选，再按代切换或暴露降级并保留旧服务；桩验证任一步失败时配置、健康与真实能力不互相矛盾。 |
| **UI-01｜记忆修复可显示旧预览、提交新筛选** | [异步预览与提交](</home/zemi/MyDev/picoclaw/web/frontend/src/components/memory/memory-page.tsx#L1781-L1816>)之间换到另一非空筛选，旧计数可回填，[后端](</home/zemi/MyDev/picoclaw/web/backend/api/memory.go#L1524-L1562>)按当前请求执行。备份和事务不能消除选错。 | 将确认绑定预览筛选快照与版本，过期禁提交，服务端校验目标；桩验晚到 A 后仍不能提交未预览 B。 |
| **UI-02｜Instructions 读失败后可全量覆盖预设** | [读取失败](</home/zemi/MyDev/picoclaw/web/frontend/src/components/instructions/instructions-page.tsx#L107-L147>)退出加载后仍可编辑，[接口](</home/zemi/MyDev/picoclaw/web/backend/api/instructions.go#L58-L87>)全量替换；用户新建并保存会丢旧预设。 | 区分空结果与读取失败，失败时禁止保存；全量写以版本作条件。验证首次 GET 失败无 PUT，重读后编辑保留既有内容。 |
| **UI-03｜晚到历史可覆盖最后一次切换** | [聊天控制器](</home/zemi/MyDev/picoclaw/web/frontend/src/features/chat/controller.ts#L398-L442>)在历史请求后直接恢复会话/连接；连续切换或在途新建时，下一条消息可能发到旧会话。 | 新建/切换共用代次或取消，过时响应不改任何状态；逆序应答和在途新建后校验活动会话、渲染和发送目标。 |
| **UI-04｜Cron 仅改名也会改变下次触发** | [编辑草稿](</home/zemi/MyDev/picoclaw/web/frontend/src/components/cron/cron-page.tsx#L83-L103>)损失时间精度/TZ，[提交](</home/zemi/MyDev/picoclaw/web/frontend/src/components/cron/cron-page.tsx#L209-L260>)重建 schedule，[服务](</home/zemi/MyDev/picoclaw/pkg/cron/service.go#L618-L639>)重算启用任务的下次运行；TZ 当前不用于算时间，但字段变化会触发重算。 | 只在编辑调度时提交 schedule；验收带亚秒或秒级时间的任务改名后 schedule、删除标志、下次运行保持不变。 |
| **CLI-01｜重新 onboard 会覆盖工作区定制** | [已有配置仍复制模板](</home/zemi/MyDev/picoclaw/cmd/picoclaw/internal/onboard/helpers.go#L64-L83>)，[复制](</home/zemi/MyDev/picoclaw/cmd/picoclaw/internal/onboard/helpers.go#L154-L193>)截断同名人格文件和技能；仅存在旧 `AGENTS.md` 时，[读取优先级](</home/zemi/MyDev/picoclaw/pkg/agent/definition.go#L73-L105>)也会让新 `AGENT.md` 遮蔽现有配置。 | 原子地只建不存在的文件，先识别旧定义；重置另行明确确认。临时工作区验重复初始化不改变新旧模板、用户文件及生效定义。 |
| **TOOL-01｜Cron 创建分两次提交** | [工具](</home/zemi/MyDev/picoclaw/pkg/tools/cron.go#L329-L362>)先创建再补 payload，[调度器](</home/zemi/MyDev/picoclaw/pkg/cron/service.go#L562-L642>)分步加锁和持久化；任务快到期或保存失败时可执行错误/残留状态。`command_confirm` 是参数，本项不推定人工审批绕过。 | 完整对象一次持久提交，成功后才发布给调度器；故障注入不留下可执行残项，立即到期也只看完整配置。 |
| **TOOL-02｜ClawHub 解压缺累计资源上限** | [远端归档](</home/zemi/MyDev/picoclaw/pkg/skills/clawhub_registry.go#L315-L324>)限压缩体，[解包器](</home/zemi/MyDev/picoclaw/pkg/utils/zip.go#L35-L117>)拦坏路径/符号链接并限单条目，但无全包字节、条目、取消预算；安装异常归档可耗资源或留下半成品。 | 暂存解包、全包限额、传播关闭/写错，校验后原子发布；验收失败不改变旧安装、不留暂存文件。 |
| **TOOL-03｜文件不覆盖模式不原子** | [写入前探测存在](</home/zemi/MyDev/picoclaw/pkg/tools/fs/filesystem.go#L956-L991>)与[原子替换](</home/zemi/MyDev/picoclaw/pkg/tools/fs/filesystem.go#L1152-L1202>)分离；并发目标可被覆盖，拒绝已存在也有未关句柄路径。 | 后端实现原子 no-replace，区分不存在与其他错误，关闭句柄；并发只允许一写成功，权限错误不降级为不存在。 |
| **REL-03｜TOS `latest` 无稳定版和前进约束** | [发布步骤](</home/zemi/MyDev/picoclaw/.github/workflows/release.yml#L196-L203>)仅检查是否勾选上传，[对象存储同步](</home/zemi/MyDev/picoclaw/.github/workflows/upload-tos.yml#L35-L49>)直接重写 `latest`；旧版补传、预发行、并发或中断可能回退或混版。未确认仓内消费者。 | 先上传和核验不可变制品，再串行原子前进稳定指针；旧版、预发行、并发与部分失败不改变现行稳定版。 |
| **REL-04｜Docker 镜像链与部署文档不一致** | [镜像流程](</home/zemi/MyDev/picoclaw/.github/workflows/docker-build.yml#L3-L9>)仅被动调用、仓内未找到调用方，[构建步骤](</home/zemi/MyDev/picoclaw/.github/workflows/docker-build.yml#L63-L76>)未指定实际 Dockerfile；[Compose](</home/zemi/MyDev/picoclaw/docker/docker-compose.yml#L46-L64>)默认用上游可变标签，按本仓部署未必运行本实现。 | 固定 fork 与版本/摘要，明确本地构建或预构建安装，配置实际 Dockerfile；新装和升级均核对核心、Launcher 的构建标识。 |
| **REL-05｜MaixCam 安装器在制品齐全前删除旧安装** | [安装器](</home/zemi/MyDev/picoclaw/site/static/scripts/maixcam/install_picoclaw.py#L64-L87>)先改旧安装再找必需的 TUI，而[构建清单](</home/zemi/MyDev/picoclaw/.goreleaser.yaml#L17-L95>)只定义核心和 Launcher。用该基线标准归档可能中途失败，未核对线上资产。 | 对齐制品清单，校验可信来源和摘要、暂存验证再切换；验证合法归档可安装，损坏/缺件时旧版可运行。 |
| **REL-06｜文档发布门禁不阻断断链，Node 声明偏低** | [站点配置](</home/zemi/MyDev/picoclaw/site/docusaurus.config.js#L20-L25>)把断链设成 warning，PR、Release、Pages 虽构建但不必阻断；[站点 engines](</home/zemi/MyDev/picoclaw/site/package.json#L43-L45>)允许 Node 18，[锁定依赖](</home/zemi/MyDev/picoclaw/site/package-lock.json#L3505-L3509>)至少需 20。未声称已发现坏链。 | 两语言断链均使 CI 失败，Node 最低版本符合整棵锁定依赖；在声明最低运行时用锁文件干净构建。 |

## P3｜低优先级整改

| 编号与问题 | 成立条件、影响及证据 | 修法与验收目标 |
| --- | --- | --- |
| **UI-05｜长会话全量取回并挂载** | 打开积累大量历史的会话时，[API 返回整段历史](</home/zemi/MyDev/picoclaw/web/backend/api/session.go#L943-L956>)，[页面遍历渲染全部消息](</home/zemi/MyDev/picoclaw/web/frontend/src/components/chat/chat-page.tsx#L395-L433>)；首屏响应、内存和节点数随历史增长。 | 历史使用游标分页，客户端按窗口渲染；长历史验收首屏字节和节点有界，切换、流式追加及向上加载不丢不重。 |
| **I18N-01｜三种 Dashboard 语言缺翻译** | [五个资源使用英语 fallback](</home/zemi/MyDev/picoclaw/web/frontend/src/i18n/index.ts#L31-L48>)；以英文非复数叶键为基准，`bn-IN`、`cs`、`pt-BR` 分别缺 48、49、47 键，`zh` 无缺失。[系统提示词区](</home/zemi/MyDev/picoclaw/web/frontend/src/i18n/locales/en.json#L1132-L1154>)是示例，用户看到混合语言。统计不等于已校验插值或语言质量。 | 补全部五语言；CI 校验键、各语言复数类别及插值形状，人工切换核对系统提示词、渠道和新增页面不出现意外 fallback。 |
| **DOC-01｜Echo 示例的认证和配置格式过时** | [示例说明](</home/zemi/MyDev/picoclaw/examples/pico-echo-server/README.md#L18-L45>)称支持 URL query 凭据，且配置缺 `type/settings`；[服务器](</home/zemi/MyDev/picoclaw/examples/pico-echo-server/main.go#L43-L50>)启用认证时只认请求头，[示例配置](</home/zemi/MyDev/picoclaw/config/config.example.json#L387-L397>)已使用嵌套结构。照抄可能连接失败，凭据也不应写进 URL。 | 文档只写 Bearer 头并对齐 `type/settings`；用无秘密 fixture 核对严格加载和协议合同，不新增 URL 认证。 |
| **DOC-02｜Cron 中文参考写错默认值** | [中文工具参考](</home/zemi/MyDev/picoclaw/docs/reference/tools_configuration.zh.md#L448-L455>)写 `false`，而[默认配置](</home/zemi/MyDev/picoclaw/pkg/config/defaults.go#L396-L401>)为 `true`；[Cron 参考](</home/zemi/MyDev/picoclaw/docs/reference/cron.md#L109-L135>)说明 `false` 是调用方确认参数的条件，不是硬禁用或可信审批。运维可能误以为命令已禁用。 | 对齐仓库文档和站点，分开描述命令开关、调用方参数与渠道限制；验收省略字段及显式旧配置的行为与说明一致。 |
| **MED-06｜语音页手动清理扩大至 `.silk`** | [筛选](</home/zemi/MyDev/picoclaw/pkg/media/cache.go#L23-L32>)和[现有测试](</home/zemi/MyDev/picoclaw/pkg/media/cache_test.go#L23-L52>)允许删过期 `tts-*.silk`，[项目合同](</home/zemi/MyDev/picoclaw/AGENTS.md#L235-L246>)仅允许手动清理超过一分钟的 `tts-*.mp3`。用户触发清理会超出约定文件范围，不代表恢复了 SILK 出站。 | 限定过期 MP3 普通文件；用临时目录验证新文件、`.silk`、目录和符号链接均保留，不加入 SILK 路径。 |
| **MED-07｜TTS 探测接口回显上游错误正文** | 已认证用户调用语音探测且上游错误响应含秘密时，[Qwen](</home/zemi/MyDev/picoclaw/pkg/audio/tts/qwen_tts.go#L160-L165>)、[MiMo](</home/zemi/MyDev/picoclaw/pkg/audio/tts/mimo_tts.go#L272-L277>)、[Voice Studio](</home/zemi/MyDev/picoclaw/pkg/audio/tts/voice_studio.go#L168-L173>)将截断正文拼入错误，[API](</home/zemi/MyDev/picoclaw/web/backend/api/voice.go#L240-L255>)返回此错误。截断不是脱敏。 | 返回分类、上游状态和可关联的请求 ID，不回显正文；桩验界面、响应和日志无示例秘密，仍能区分鉴权、配额及暂时故障。 |
| **MOD-05｜Codex CLI 扫描失败缺少明确终态** | [读取循环](</home/zemi/MyDev/picoclaw/pkg/providers/cli/codex_cli_provider.go#L166-L226>)未读 `Scanner.Err`；有文本后读取中断可能和完整 `stop` 无法区分。[测试](</home/zemi/MyDev/picoclaw/pkg/providers/cli/codex_cli_provider_test.go#L164-L178>)明确允许返回已有部分文本，本项不否定该行为。 | 区分完整、可用部分和失败，保留可用部分文本；验证超长记录、失败事件或中断均不伪报正常结束，正常输入不回归。 |
| **AUTH-04｜登录限流与入口识别不一致** | [登录](</home/zemi/MyDev/picoclaw/web/backend/api/auth.go#L147-L159>)按[连接对端](</home/zemi/MyDev/picoclaw/web/backend/api/auth_login_limiter.go#L53-L58>)限流，与[入口的可信代理处理](</home/zemi/MyDev/picoclaw/web/backend/middleware/access_control.go#L36-L53>)不同；同一反代使不同用户共享一个桶，[过期清理](</home/zemi/MyDev/picoclaw/web/backend/api/auth_login_limiter.go#L32-L50>)也未回收其他地址的桶。表现为连带限流和状态增长，未认定认证绕过。 | 共用可信代理身份解析、给限流状态设上界和过期回收；桩验合法不同来源不互相锁定，非可信来源不能影响桶身份，过期状态可回收。 |

## 值得保留

- [主库删除、摘要失效和清理入队同事务](</home/zemi/MyDev/picoclaw/pkg/memstore/governance.go#L341-L382>)；[Launcher 在停止旧 Gateway 前检查启动条件](</home/zemi/MyDev/picoclaw/web/backend/api/gateway.go#L1418-L1445>)，并有[保护运行中进程的回归用例](</home/zemi/MyDev/picoclaw/web/backend/api/gateway_test.go#L2181>)。
- [Discord](</home/zemi/MyDev/picoclaw/pkg/channels/discord/discord.go#L549-L568>)和[飞书](</home/zemi/MyDev/picoclaw/pkg/channels/feishu/feishu_64.go#L617-L635>)的对应消息路径先授权再下载；[LINE 回调先限长并验签](</home/zemi/MyDev/picoclaw/pkg/channels/line/line.go#L147-L175>)。[HTTP 守卫](</home/zemi/MyDev/picoclaw/pkg/utils/http_guard.go#L76-L224>)可校验目标与直接拨号；使用代理时仍需核对其解析、路由和信任假设，不能把该守卫视为所有客户端已有的保护。
- [`required` 执行隔离不可用时拒绝启动](</home/zemi/MyDev/picoclaw/pkg/isolation/runtime.go#L402-L438>)；`preferred` 有明确降级。[聊天正文经过 Markdown 清洗，思考使用纯文本](</home/zemi/MyDev/picoclaw/web/frontend/src/components/chat/assistant-message.tsx#L238-L249>)；[日志列表有 2000 行上限](</home/zemi/MyDev/picoclaw/web/frontend/src/hooks/use-gateway-logs.ts#L7-L35>)。这些是局部控制，不替代端到端授权、出站与恢复验证。

## 覆盖范围与审查深度

- 固定提交清单共 **1859 个文件**（1853 普通、6 可执行，无符号链接或子模块，合计 25,726,912 字节）。`git ls-tree -rlz` 输出的 SHA-256 为 `d3187f5fcbfc6512a661b97b84a579c36107699da44eeb500e8ed41c3abb0974`。清点核对了 Git 对象/长度、1794 个 UTF-8 文件及 65 张图片的可读性；20 个 YAML、19 个 JSON、8 个 Bash、1 个 Python 和 2 个 SVG 通过对应解析或语法检查，3 个 JSONC 由 `tsc` 校验。盘点 368 个 Markdown，419 个简单相对链接候选的静态核查无诊断；不是全站锚点或所有链接的验证。
- 下表计数为主审对固定提交的唯一归属，合计 1859，零重零漏仅指清单归属。共享调用链交叉审阅；归属或静态解析不等于逐行精读，也不等于用例覆盖率。

| 并行分片 | 归属文件 | 精读重点与覆盖边界 |
| --- | ---: | --- |
| 记忆 / 存储 | 157 | Schema 门禁与迁移、写入事务、主库和账本、清理回执、域及受众、备份/还原/回滚；重点核对故障与并发窗口。 |
| Agent / 会话 | 213 | 主循环、提示词、出站、队列/恢复、主动候选、Evolution 和会话状态；共享权限路径重点追踪。 |
| Provider / 媒体 | 124 | 模型传输、SSE 完成语义、回退、语音与凭据边界；未确认 Bedrock 或 Anthropic OAuth SDK 的提前结束行为。 |
| 渠道 / 设备 | 215 | 210 渠道文件与 5 设备文件，约 24 个适配器、75 个 Go 测试文件；精读共享链、设备和高风险通道，其他协议/平台抽查，非逐租户验证。 |
| 工具 / 沙箱 | 207 | Cron、文件管理、归档安装、工具上下文与鉴权、隔离启动策略；未做宿主沙箱逃逸试验。 |
| Launcher / Gateway 后端 | 244 | 首设与会话、配置和进程重载、升级、主动投递 API 与目的地管理；以源码/API 契约为主。 |
| Dashboard / 模板 | 236 | 含 213 个前端文件；重点为表单与 API、切换和流式状态、治理确认、五语言与默认模板；未做交互 E2E。 |
| 发布 / 文档 / 其他 | 463 | CI、容器、制品、安装、文档站、部署配置及剩余文件清点；无实际发布、镜像运行或部署。 |

## 验证结果与缺口

- **Go：部分通过，全量未通过验证。** Go `1.27.5-X:nodwarf5`，固定提交的临时可写副本，在 `bwrap` 无网/PID 隔离中执行 `go test -json -p=5 -tags stdjson,goolm ./... -count=1 -timeout=120s`，`GOFLAGS=-mod=readonly`、`GOTOOLCHAIN=local`、`GOPROXY=off`、`GOSUMDB=off`、`CGO_ENABLED=0`。118 个包中 25 个通过、12 个无测试、81 个构建或 setup 失败；792 个 `pass` 测试事件（含子测试）、0 个 `skip`。已运行的测试未见断言失败，整体退出 1；离线缓存缺 `golang.org/x/crypto@v0.60.0`、`golang.org/x/net@v0.64.0` 等，不能从未执行的包推断通过。定向 `pkg/memstore` 和 `pkg/providers/openai_compat` 通过；Cron 19 个、integration 1 个测试通过。早期只读工作目录的 Cron 临时写失败已用可写副本复核。
- **Dashboard：lint、类型与构建通过。** Node 24.22.3、pnpm 12.8.1，使用现有依赖，无下载。ESLint 0 错误、8 条既有 Hooks 警告；应用和 Node 的 TypeScript 检查通过，`tsc -b` 与 Vite 构建完成（7150 个模块）。非默认运行器曾报 `__dirname`，默认构建未出现，未作为产品缺陷。
- **文档站：** Docusaurus 的 `en`、`zh-Hans` 均构建成功，有缓存/Browserslist 提示，不等于全链严格无警告。**未做：** Go race、依赖漏洞扫描、Docker 集成、真实聊天租户或外部 Provider、浏览器 E2E、真实数据的还原/迁移、真实发布。未访问真实运行数据或启动 Gateway，未联网、拉依赖或提交。工作区仅调整本审查文档，未改运行逻辑。
- **报告本身：** `make lint-docs`、Git 已跟踪/暂存 diff 的空白检查通过；本报告未跟踪，另校验其格式、66 个唯一问题 ID 和全部源码链接的固定提交路径、行号范围。该链接检查不取代对证据语义的审阅。

## 整改顺序与复审门槛

1. **先修数据保全（MEM-01 至 MEM-07）。** 最新有效账本及未决义务不可回滚；校验、快照、互斥、安装和回滚需共用明确边界，失败保持未就绪。维持 SQLite 单连接、事务内只用 `tx`、已有库仅显式 v3 → v4，不加启动自愈；迁移/恢复不得改变归属和受众。用临时双库、可控交错、断点和两个进程核对结果、回执、路径与义务集合，不只看退出码。
2. **并行修身份和受众边界。** 先收紧 Dashboard 首设/会话/升级、企业微信及设备/Broker 身份，再统一主动投递的地址、受众、域与授权代次。对普通会话、模型工具和后台发送分别验收，公共范围、失效许可和不可信来源都应失败关闭。不以默认关闭、静默回复或前端确认代替发送端检查。
3. **明确消息与流的终态，再收尾配置和交付。** 入站、出站、停机、流式和渠道重载必须区分确认成功、失败和不确定；发布须原生控制草稿/预发行及稳定指针。保留旧配置兼容和 MP3 约定，不恢复 SILK；配置、CLI、渠道、记忆行为变更时同步仓库文档与双语站点，Dashboard 文案覆盖五语言。
4. **复审门槛：** 关闭全部 22 项 P1，并为 P2 明确修复排期。针对被离线缓存阻断的 Go 包补齐本次没跑到的测试，按影响补 race、临时归档故障注入、桩协议、长列表和发布干跑；需要真实租户、真实平台或发布权限的验收单独安排，不能以静态证据或构建成功替代。

---

## 代码核实复审与整改方案（2026-12-14）

**复审范围与方法：** 固定基线仍为 `d165d3e1`（工作区仅有本报告未跟踪文件）。逐项读取当前源码核对报告引用的文件、行号和行为，必要时追到调用链与现有测试；未修改业务代码，未运行 Go/前端测试。以下路径均相对仓库根目录。

**复审总结论：** 66 项均经源码复核，无推翻项；其中 P1 22 项全部成立，P2 36 项全部成立（TOOL-02、MOD-05 部分成立且问题描述需修正），P3 8 项全部成立。报告对问题的定性、成立条件和等级划分可信，整改可进入实施排期。下列条目同时修正了原报告的行号偏差、范围遗漏与表述不准之处；整改方案落到具体函数、数据结构、不变量与验证点。

**需修正/补充的原报告细节：**

| 编号 | 原报告 | 复核修正 |
| --- | --- | --- |
| MEM-02 | 行号 `restore.go:293-325` | 应为 `293-337`；`memory.ledger_path` 当前未接线（`Store` 只用固定 `LedgerPathFor`），异目录实际触发条件是主库 `memory.db_path` 所在目录在新旧配置间变化 |
| MEM-07 | 单库/整机混合描述 | 需按分支区分：单库 `Open` 对缺对象设 `pendingMigration`；整机 `Open` 严格，但 `DomainRegistryOK=false`/`LedgerReady=false`/pending 义务仍只写入 `Health` 并报 `Applied:true` |
| PRO-02 | 条件描述 | 同一轮心跳先取候选再读历史，误判主要出现在一次心跳写回之后；`NoHistory` 只限制历史加载，不是受众门禁 |
| PRO-05 | “给多个 Agent 绑定进程默认 Provider / 聊天接收方” | 核心成立，但实际是桥接器共用进程默认 provider 与 `Agents.Defaults` 默认模型，对全部 workspace 回合记录调用；接收方是模型 Provider/model 端点，且不经过 `memory.allowed_chat_recipients` 检查 |
| MOD-01 | “暂不认定 SDK 有同样缺陷” | OpenAI/Gemini 成立；补充源码显示 Bedrock 初始 `finishReason="stop"` 且未记录 `MessageStop`，Anthropic 空 `StopReason` 默认 `stop`，需纳入同一合同测试 |
| MOD-05 | “有文本后读取中断” | 部分成立/表述需修正：`Chat` 先完整缓冲 stdout 再解析，不存在流式读取中断；真实问题是 Scanner 默认 64 KiB 行上限且未查 `scanner.Err()`、已有文本时忽略 `error/turn.failed`、非零退出只要有 stdout 即成功 |
| TOOL-02 | 行号 `clawhub_registry.go:315-324`；“留下半成品” | 资源预算缺失成立；压缩体限额实际在 `368-415`；`DownloadAndInstall` 错误路径已清理并恢复旧安装，但解压直接写最终目录，进程崩溃或直接调用 `ExtractZipFile` 会留半成品 |
| AUTH-02 | “设置密码与 cookie 在 auth.go:316-323” | 设置 cookie 在 `handleLogin`（`auth.go:187`），`316-323` 只有 `SetPassword`；实际缺陷是登录/改密都不轮换或吊销进程级共享 cookie |
| CFG-04 | 仅点名工具配置写入 | 范围更广：`config` 的 PATCH/PUT 与 web-search 保存点也未加锁；两文件写顺序是先 `.security.yml` 后 `config.json`，无配对回滚 |
| REL-04 | 构建步骤未指定 Dockerfile | 补充：Compose 同时有本地 `build` 上下文（`up --build` 可构建本仓），但默认 `image:` 与文档 `pull` 指向上游可变标签；要区分这两条路径 |
| UI-05 / REL-06 / CFG-03 / CLI-01 | 个别闭合行号略偏 | 分别修正为 `session.go:943-958`、`package-lock.json:3508-3510`、`config-page.tsx:337-342`、`definition.go:80-106` |

**建议实施顺序（按依赖与阻断关系）：**

1. **数据与恢复边界（P1：MEM-01～07 + P2：MEM-08/09）：** 先统一跨进程资源锁与快照屏障（MEM-05/04），再修账本比较与路径解析（MEM-02/03），清理归并（MEM-01）和还原完成判定（MEM-07）最后接入同一套“结构 vs 义务”语义；回滚路径记录（MEM-06）与这些改动同批验收。
2. **身份、出站与受众（P1：AUTH-01～03、CH-01～04、MSG-01、PRO-01/02；P2：PRO-03～05、MSG-03/04、CH-05～08）：** 先收紧认证入口与消息身份，再让所有发送路径共享“确认成功/确定失败/部分成功/结果不明”的终态和受众校验；PRO-03 必须在 PRO-02 之后开放。
3. **模型流与配置/发布（P1：MOD-01、CFG-01、REL-01/02；P2：其余 MOD/MED/TOOL/CFG/UI/REL）：** 先明确流式终态与配置维度不丢失，再处理资源预算、前端竞态、发布状态与文档一致性。
4. **每批收尾：** 按第 2.3 节运行受影响包的 `go test -tags 'stdjson,goolm'`（并发相关补 `CGO_ENABLED=1 go test -race`）；前端改动跑 `pnpm run lint` 与 `pnpm run build`；文档改动跑 `make lint-docs`，涉及站点时跑 `cd site && npm run build`。

### P1 复审与整改（22 项）

#### MEM-01｜遗忘清理把“无法核验”记成“已确认不存在”

- **复审：成立。** `pkg/memstore/cleanup.go:374-386` 清理前写入全部 `running`；`cleanup.go:253-261` 在 `unavailable + root_no_match` 且 prior 为 `running/removed` 时提升为 `verified_absent`，`cleanup.go:404-409` 同步扣减 `Unavailable`；`pkg/memory/cleaner.go:105-115` 的 `root_no_match` 只说明本次扫描未匹配到完整 HMAC，cleaner 自己标注 `(unverifiable)`；`cleanup.go:431-447` 在全归并后直接完成 job，`recovery_test.go:259-313` 断言了错误期望。行号准确。
- **整改方式：**
  1. `normalizeCleanupReceipts` 删除 `previous.State == ReceiptRunning` 的自动提升；`running/removed + root_no_match` 保持 `ReceiptUnavailable`（原因码如 `prior_attempt_unverified` / `root_no_match_unverifiable`），不再扣减 `Unavailable` 或计入 `AlreadyAbsent`。
  2. 扩展 cleaner 回执契约，新增显式“缺失证明”字段/状态：只有后端确认会话可读且全量目标扫描成功证明目标不存在时才允许输出 `verified_absent`；`root_no_match` 永不作为证明。若旧实现无法给出证明，统一保守按不可核验处理。
  3. `RunCleanupJobs` 仅在所有 locator 回执为 `removed` 或带证明的 `verified_absent` 时 `CompleteJob`；其余走 `BlockJob`，保持 `RecoveryStatus.Ready=false`，等待 owner `requeue-job` 或 `ReplayForget`。
- **回归验证：** 更新 `pkg/memstore/recovery_test.go:259-313` 期望为回执 `unavailable`、job `blocked`、`Ready=false`；在 `cleanup_test.go` 覆盖删除前中断后消息仍在（重试正常 `removed` 并完成）、仅 `root_no_match`（阻塞）、显式证明路径、部分 locator 可核验部分不可核验时整体不得完成。

#### MEM-02｜整机还原可能漏查归档里的旧遗忘账本

- **复审：成立（行号修正为 `pkg/statebackup/restore.go:293-337`）。** `checkFullLedgerFreshness` 用当前 `targetWorkspace + pending.MemoryDBPath` 算出 `relMemoryDir`（:294-295），仅按该相对目录拼 `tmpDir/workspace/<rel>/forget-ledger.db`（:299）；当前库目录在 workspace 外（:296-298）、归档账本缺失（:300-305）、活动账本缺失/损坏（:307-312、:317-322）均直接 `return nil`。安装后的 `validateRestoredMemory`（:516-549）只按恢复后的配置检查自身，不再比较还原前账本；`full_test.go:263-322` 只测同一 `data/memory.db` 路径。补充：`memory.ledger_path` 字段当前未读取，账本固定在同目录；实际触发条件是主库 `db_path` 目录在新旧配置间变化。
- **整改方式：**
  1. 在解压目录读取归档 `home/config.json`，按归档配置解析归档 `workspace`/`memory.db_path`（相对归档 home 解析到 `tmpDir` 内）；当前侧按目标配置/`pending.MemoryDBPath` 解析。禁止只按当前 `relMemoryDir` 定位归档账本；归档侧同时校验实际账本候选唯一。
  2. 任一必需路径无法解析、越出允许目录、多候选、账本缺失/损坏时，常规还原在替换任何文件前拒绝；`RequestFullRestore`（暂存前）与 `ApplyPendingFullRestore`（替换前）都要执行。双方账本不可读的灾备场景另设显式授权、隔离的流程。
  3. 与 MEM-03 共用账本比较器，并在安装后用恢复后的配置做身份/结构复核。
- **回归验证：** 扩展 `pkg/statebackup/full_test.go:263-322`：归档使用旧 `old/memory.db`、当前使用 `new/memory.db`，当前账本更新且有已 `applied` 的遗忘、归档账本陈旧；断言在 `moveCurrentInstall` 前拒绝，原文件与账本字节不变且无 `pre-full-restore-*` 产物。补充归档账本缺失、非法/越界归档配置、当前账本损坏、真正空安装可迁入。

#### MSG-01｜出站重放与主动文本投递把发送失败当成功

- **复审：成立。** `pkg/channels/manager.go:2129-2141` 分段循环与单段分支都丢弃 `sendWithRetry` 返回值并固定 `return nil`；`manager.go:1616-1693` 的失败终态与消息 ID 未向上传播，失败回调只在 `outbound_kind=final` 触发。`pkg/agent/outbound_outbox.go:112-118` 以 `send` 返回 `nil` 即删除；`pkg/agent/agent_inject.go:25-33` 对 `outbox_replay=1` 直接返回。`pkg/gateway/gateway.go:563-582` 将 `ChannelManager.SendMessage/SendMedia` 注入主动服务，`pkg/proactive/service.go:187-206` 以无错置 `OutcomeSent`，`http.go:97-112` 返回 200/`ok:true`。行号准确。
- **整改方式：**
  1. 定义统一出站结果（如 `DeliveryResult{State confirmed|partial|failed|unknown, MessageIDs, FailedPart, Err}`），`sendWithRetry`/`sendMediaWithRetry` 产出终态；保留现有 `SendMessage(error)` 兼容时，新增返回结果的方法供同步调用方、outbox 与主动服务使用。
  2. 分片逐段记录结果；确定失败或结果不明时停止并返回已确认段与失败段，部分成功不得报 `nil`。
  3. `outbound_outbox.Drain` 仅 `confirmed` 才 `remove(entry.ID)`；`failed` 保留并 `bump` 重试计数；`unknown` 保留但标记待核对，不自动重复发送（防重复，可用消息 ID 去重）。移除失败回调对 replay 的盲目跳过，避免重复入队与计次不可达。
  4. 主动 `Service.Send/SendMedia` 只由实际 `confirmed` 回执置 `sent`；`partial/unknown/failed` 分别回执；HTTP 只有 `sent` 返回 2xx/`ok:true`；Gateway 注册返回结果的发送适配器（含媒体）。
- **回归验证：** 用真实 `ChannelManager` + 桩渠道验证单/多段成功、确定失败、重试耗尽、结果不明；`outbound_outbox_test.go` 验证失败保留、恢复投递后清除、unknown 不误删；`proactive/service_test.go`、`http_test.go` 验证失败/不确定/部分成功不得返回 `sent`/`ok:true`。

#### CFG-01｜保存无关设置会覆盖自定义会话维度

- **复审：成立。** `pkg/config/config.go:515-529` 在自定义 `dimensions` 无匹配预设时保持 `dm_scope` 为空；`web/frontend/src/components/config/form-model.ts:149,397` 将空值回落为 `per-channel-peer`；`config-page.tsx:312-321` 强制非空、`:590-614` 在任意 `configDirty` 时提交 `session.dm_scope`；`web/backend/api/config.go:168-183,201-202` 只要 patch 含 `dm_scope` 就删除旧 `dimensions` 并重算。行号准确。
- **整改方式：**
  1. 前端表单增加 `dmScopeMode: "preset" | "custom"`（或 `dmScopeDirty`）状态：读取时若 `session.dm_scope` 为空且存在自定义 `dimensions`，显示“自定义/保持现状”，不回落默认预设；只有用户显式切换预设才标记 dirty。
  2. 保存时仅在 `dmScopeDirty` 或用户主动修改会话维度时提交 `session.dm_scope`（及配套 dimensions）；只改无关设置时不提交 `session`。
  3. 后端 `config.go:168-202` 仅在 `dm_scope` 实际变化或显式携带新 dimensions 时才清空重建；无效组合保持原值并返回 400，不静默覆盖。
- **回归验证：** 后端测试构造 `dimensions:["chat","topic"]` 且无 `dm_scope` 的配置，PATCH 无关字段后重读维度和路由不变；显式切换预设时重建；前端 `pnpm run lint`/`pnpm run build` 并手工验证只改无关设置与主动切换两种路径。

#### MOD-01｜模型流未完整结束却被当作成功

- **复审：成立。** `pkg/providers/openai_compat/provider.go:758-799` EOF 后只查 `scanner.Err()`，不检查是否见过 `[DONE]`（:661-667 识别）或 `finish_reason`，`:826-828` 空值补 `stop` 并返回成功；`pkg/providers/httpapi/gemini_provider.go:534-616` 读环结束不校验完成信号，`:618-629` 无条件合并工具调用，`:632-644` 空原因归一为 `stop`；`pkg/agent/pipeline_llm.go:645-690` 据此把截断文本当最终答复或执行已收集工具调用。补充核实：`pkg/providers/bedrock/provider_bedrock.go:317` 初始 `finishReason="stop"`、`:329-430` 只查 `stream.Err()` 未记录 `MessageStop`；`pkg/providers/anthropic/provider.go:376-384` 将空 `StopReason` 默认成 `stop`，需纳入同一合同测试。
- **整改方式：**
  1. OpenAI 兼容解析器记录 `sawDone`、`sawFinishReason`；EOF 时两者皆无返回类型化流截断错误（携带已有文本/工具参数的部分结果），不得补 `stop`；有任一完成信号才正常返回。
  2. Gemini 要求 `finishReason` 或显式完成标记；`normalizeGeminiFinishReason` 不再把空原因改写成 `stop`；工具调用仅在完整结束后组装返回。
  3. Agent 收到流中断错误时不执行累积工具调用、不把截断文本作为最终答复；保留“已向用户流式输出后不自动重试”的保护，用错误类型/部分结果标志区分。
  4. Anthropic/Bedrock 包装层记录 `message_stop`/`MessageStop`、拒绝空 `StopReason`，SDK 流使用同一合同测试验证。
- **回归验证：** `openai_compat/provider_test.go`、`httpapi/gemini_provider_test.go`、`bedrock`/`anthropic` provider 测试覆盖：无 `[DONE]` 且无 `finish_reason` 的截断文本、截断工具调用、仅 `finish_reason`、正常 `[DONE]`、scanner 错误；`pkg/agent` 验证截断流不执行工具、不落最终答复。

#### MEM-03｜账本无法比较或身份不同，常规还原仍可能放行

- **复审：成立。** `pkg/statebackup/restore.go:313-336` 的 `ledgerWatermark`（:339-355）只取 `ledger_uuid`、`MAX(seq)`、pending 数，不比较 `key_id` 或逐项义务；同 UUID 只查 `backupSeq < activeSeq || backupPending < activePending`，异 UUID 仅以 `countFullMemoryEntries==0` 放行；活动账本读失败（:317-322）和条目计数失败（:329-332）均 `return nil`。`pkg/memstore/backup.go:765-811` 的 `ensureLedger` 在活动账本缺失/打不开时也直接放行，`:813-829` 的 `compareRestoreLedger` 同样只用 UUID/序号/pending，`ledgerProof.KeyID`（:754-759）未使用。行号准确。
- **整改方式：**
  1. 扩展 `ledgerProof` 与比较器：读取并比较 `ledger_uuid`、`key_id`、最高 `seq`、pending/blocked/applied 义务集合摘要，按 `seq` 逐条核对 `status/request_id/selector_digest/target_manifest`；备份账本必须包含活动账本全部义务且状态一致；同 UUID 但 KeyID 不同、同水位但义务不齐均拒绝。
  2. 常规还原前，活动账本缺失、损坏、打开/查询失败、条目计数失败一律返回错误，不得跳过；只有能证明目标完全未初始化（无 memory DB、无账本文件、无 entries/operations/jobs 历史）时才允许异身份迁入并显式记录；损坏账本走单独、显式授权且隔离的灾备流程。
  3. 单库 `ensureLedger`/`compareRestoreLedger` 与整机 `checkFullLedgerFreshness` 共用实现；单库在 `moveRestoreTargetsToRollback` 前、整机在 `moveCurrentInstall` 前执行，安装后再复核。
- **回归验证：** 扩展 `pkg/memstore/backup_test.go`（现有 `TestRequestRestoreRejectsStaleLedger`）与 `pkg/statebackup/full_test.go`：缺失/损坏/不可读、KeyID 不同、同 seq 缺 pending/少 applied、异 UUID 且 entries 被遗忘到 0、真正空目标；断言拒绝发生在任何文件移动前。

#### MEM-04｜在线记忆备份的主库和账本不是同一个逻辑时点

- **复审：成立。** `pkg/memstore/backup.go:225-268` 先 `wal_checkpoint`，再 `VACUUM INTO memorySnap`，随后 `BackupTo(ledgerSnap)`，两库快照之间无共同写屏障；`BackupManifest`（:118-131）无主库 revision 与账本水位/义务配对证明。`pkg/memstore/governance.go:341-386` 主库删除+入队事务提交后才 `MarkApplied`；若在两快照间完成，归档会保留旧条目且无 cleanup job 而账本为 `applied`。`pkg/memstore/recovery.go:37-47`/`reconcile.go:43-61` 只处理 pending；`recovery.go:88-125` 只统计 pending/blocked，不校验已 applied 义务。整机 `pkg/statebackup/archive.go:233-244,290-304` 也逐 SQLite 文件独立快照。行号准确。
- **整改方式：**
  1. 建立覆盖主库与账本的共同快照写屏障：所有改写 `entries`/`memory_operations`/`memory_jobs`/`forget_journal`/`forget_receipts` 的入口（Forget、Replay、Reconcile、MarkApplied、SaveReceipts、cleanup 终态）持共享写锁（进程内 RWMutex + MEM-05 的跨进程资源锁）；`CreateBackup` 持独占屏障完成两库快照；整机备份对 `memory.db` + `forget-ledger.db` 成对快照。
  2. 在备份/整机 manifest 写入配对证明：主库 schema 与 revision、账本 UUID/KeyID/水位/义务摘要；保持格式版本兼容，旧归档缺证明时保守拒绝常规还原或按更严格校验处理。
  3. 恢复前隔离校验所有义务：不仅 `pending/blocked`，`applied` intent 也必须在恢复出的主库中找到对应删除/操作证据（如 `memory_operations`/清理状态/一致 revision）；无法核对则拒绝或保持未就绪隔离，旧条目不得进入普通检索。保留 cleanup 义务按 `RecoveryStatus` 继续处理。
- **回归验证：** 临时双库构造“主库旧 + 账本新（applied）”与反向组合，断言 `RequestRestore`/整机应用拒绝或隔离未就绪且 `Search/Retrieve` 不含旧条目；用屏障钩子在两次快照间触发 Forget+MarkApplied，验证阻塞或配对证明识别；一致快照正常还原并保留清理义务。

#### MEM-05｜备份、还原与 Gateway 没有共用可靠的资源互斥

- **复审：成立。** 整机锁在 `<home>/backups/.full-backup.lock`（`pkg/statebackup/full.go:26,169`、`restore.go:33,112,131`），单库锁在 `<memoryDir>/backups/.backup.lock`（`pkg/memstore/backup.go:37,205-206,227`），`acquireWorkspaceMemoryLock` 复用 memoryDir 锁（`archive.go:31-42`）。`restore.go:164-171` 取单库锁后，`:190` 的 `moveCurrentInstall`（:417-437）会把包含锁文件的 workspace/memory 整体重命名进回滚目录，原路径锁失效，`fullLock.Release` 删除原路径时可能误删后继者新锁。Gateway `pkg/gateway/gateway.go:185-215` 仅依赖 `pkg/pid/pidfile.go:51-79` 的非原子 PID 检查，且整个持库期不持锁。锁实现本身用 O_EXCL+mtime 心跳、5 分钟过期、释放无 token 校验（`backup.go:66-105`、`full.go:117-156`）。
- **整改方式：**
  1. 在不会被还原替换的稳定目录（如 `<PICOCLAW_HOME>/.locks/`）建立统一锁管理，按 `filepath.Clean` + `EvalSymlinks` 规范化后的资源绝对路径生成稳定键（home/workspace/memoryDir）；使用 OS 建议锁（flock/LockFileEx）或带唯一 token 且释放前校验归属的锁文件，取消仅靠 mtime 抢占和无条件 `os.Remove`；多资源固定顺序加锁。
  2. Gateway 从打开 Store/监听前到退出全程持有资源锁；单库/整机备份、还原暂存/应用、CLI/Launcher 均获取同一锁；PID 文件仅作诊断展示。
  3. 还原前检测路径重叠与跨文件系统（`os.Rename` 的 EXDEV），明确拒绝或采用受支持流程；异常退出后锁可安全回收重试。
- **回归验证：** 双进程测试（Gateway 持锁/打开 DB 时另一进程备份或应用还原必须拒绝/等待）；不同监听地址、相对路径/符号链接别名映射到同一锁；异常退出后新进程可安全获取；还原移动 workspace 后锁仍有效；跨文件系统按声明策略拒绝或工作。

#### MEM-06｜整机回滚未按原路径恢复自定义安装

- **复审：成立。** `pkg/statebackup/restore.go:417-437` 对 home 外的自定义路径用 `rel = filepath.Base(path)` 存入回滚目录，不记录原路径；`restoreRollback`（:579-608）只按条目名识别 `config.json`、`.security.yml`、`workspace`，其余一律恢复到 `home/<entry.Name()>`（:595-597）；自定义 workspace 或配置遇到后续安装失败时原件留在回滚目录或被放错位置，函数仍返回 `nil`。
- **整改方式：**
  1. `moveCurrentInstall` 每步成功记录 `{OriginalPath, RollbackPath, Kind}`，写入回滚目录内的 `rollback-manifest.json`（含版本、顺序、installed 列表）；回滚严格按记录逆序移动，不再按 basename 推断目标。
  2. 替换前校验路径重叠/包含关系（workspace、config、home、backupDir、rollbackDir 不得互相覆盖）及跨文件系统策略；`rollbackFull` 只清理本次安装记录的文件/路径。
  3. 回滚后逐项核验原路径存在且内容一致；任一步失败返回明确“回滚失败”并保留/报告原件位于回滚目录的保全状态，不虚报成功；补偿旧 staging 时不得误删原数据。
- **回归验证：** 在 `pkg/statebackup/full_test.go` 使用自定义外部 workspace（basename 非 `workspace`）与自定义配置文件路径，逐阶段注入 `installExtracted`、`rewriteWorkspaceConfig`、`config.LoadConfig`、`validateRestoredMemory` 失败；断言原路径与内容恢复或显式失败报告，不发生 `home/<basename>` 错位恢复；路径重叠在移动前拒绝。

#### MSG-02｜已确认排队的入站消息可在写盘或恢复失败时丢失

- **复审：成立。** `pkg/agent/busy_queue.go:53-65` 的 `push` 无条件成功；`saveLocked`（:139-179）无返回值并静默忽略临时文件/chmod/写入/关闭错误；启动重放（:206-236）发布失败仍 `clear()`（:89-94）；在线释放 `popAll`（:238-267）先删并落盘再发布；`pkg/agent/agent.go:172-244` 启动恢复异步执行，主循环同时可入队并消费，`clear` 可清掉新消息。行号准确。
- **整改方式：**
  1. `queuedInbound` 增加稳定 ID；`saveLocked` 返回错误，采用临时文件 + fsync + rename（必要时文件锁）成功后才修改内存并返回成功；写盘失败回滚内存、返回错误，调用方不得确认入站 receipt。
  2. 启动恢复与在线释放改为逐条“领取（按 ID）→ 发布 → 确认（按 ID）删除”；发布失败保留；禁止整体 `clear()`；启动恢复在消费循环开始前完成，或使用按 ID 条件删除与消费端去重，防止清除恢复期间新入队消息以及发布成功但确认前崩溃导致丢失/重复。
  3. 队列满或写入失败回退 steering 并明确告知；重复启动/停止幂等。
- **回归验证：** `busy_queue_test.go` 注入 mkdir/rename/写盘失败、发布失败、确认前中断、恢复期间并发 push、旧快照外的新消息；断言失败保留、新项不被清、最终至多投递一次、重试可成功。

#### AUTH-01｜Dashboard 首设缺少管理员授权和原子保护

- **复审：成立。** `docker/Dockerfile.launcher:64-65` 与 `site/static/scripts/maixcam/install_picoclaw.py:191-199` 默认带 `-public`，`docker/docker-compose.yml:60-62` 端口未限宿主回环；`web/backend/api/auth.go:272-290` 未初始化时无需会话；`:272-277` 预检与 `:316-320` 保存分离；`web/backend/dashboardauth/store.go:66-78` 与 `sql.go:19-21` 为无条件 upsert；`web/backend/launcherconfig/password_store.go:44-66` 锁内 load 后直接覆盖保存。
- **整改方式：**
  1. 默认仅监听回环：Compose 端口绑定 `127.0.0.1`，Dockerfile 镜像与 MaixCam 安装器默认不带 `-public`；保留显式公开选项并给出风险提示。远程首设需本机交付的一次性 bootstrap 凭据（启动时生成并仅本机可读/日志一次性打印）或本机来源校验；无有效凭据拒绝。
  2. 两种存储实现原子“仅空初始化”：SQLite 使用 `INSERT ... ON CONFLICT DO NOTHING`（单事务/`BEGIN IMMEDIATE`）并检查 `RowsAffected`，已有密码返回冲突；文件存储用跨进程锁 + 仅当哈希为空时原子写入；首设与改密分离，改密走已认证会话。
  3. 存储读取错误、损坏状态一律 fail closed，不视为未初始化。
- **回归验证：** `web/backend/api/auth_test.go`、`dashboardauth/store_test.go`、`launcherconfig/password_store_test.go`：新卷首次、已有密码不被首设覆盖、并发首设最多一个成功、重置、非回环无凭据拒绝、合法一次性凭据、损坏存储拒绝。

#### AUTH-02｜Dashboard 会话不能由服务端单独注销或改密吊销

- **复审：成立（表述修正）。** `web/backend/main.go:622` 启动生成单一共享 cookie 值；`web/backend/middleware/launcher_dashboard_auth.go:33-36,290-296` 只与共享值常量时间比较；登出 `auth.go:217-226` 只清客户端 cookie；设置 cookie 在 `handleLogin`（`auth.go:187`），`auth.go:316-323` 只有 `SetPassword`；实际缺陷是登录/改密均不轮换或吊销该共享值，服务端无过期/吊销状态。
- **整改方式：**
  1. 服务端会话表：每次登录签发随机令牌（仅存哈希），记录创建时间、过期时间、吊销状态；cookie 只携带令牌；中间件查表校验并用服务端时钟判断过期。
  2. 登出仅吊销当前令牌；修改密码吊销全部既有会话（是否保留当前会话需固定并文档化）；重启会话语义明确（持久化到 launcher-auth.db 或重启全部失效）。
  3. 本地自动登录/一次性凭据也签发独立会话令牌，不共用全局值。
- **回归验证：** `launcher_dashboard_auth_test.go`、`auth_test.go`：两次登录令牌不同、登出后旧 cookie 401 且其他会话按设计不受影响、改密使全部旧会话失效、过期按服务端时钟、重启语义符合文档。

#### AUTH-03｜Dashboard 自更新未绑定可信发布者

- **复审：成立。** `web/backend/api/update.go:15-18,40-45` 接受调用方 `url`/`binary`；`pkg/updater/updater.go:389-415` 允许任意 `github.com` owner/repo 及包含 `api.github.com` 的 URL；`:328-365` 从远端元数据/checksum 取 URL 与摘要，`:94-113` 仅比对 SHA-256 无发布者签名；`:665-696` 在归档内按任意名称取二进制。普通非 GitHub URL 会回退官方 latest，但任意仓库、子串 URL 与未受信摘要路径成立。
- **整改方式：**
  1. Web 更新 API 只接受应用官方渠道/版本枚举（或固定目标），由服务端固定 owner/repo、平台、架构与目标二进制名，忽略/拒绝客户端传入的 `url`/`binary`；CLI 自定义来源需独立显式授权参数与确认。
  2. Updater 强制 HTTPS 与官方主机白名单、限制重定向；校验发布者签名/构建证明（如 sigstore/cosign 或仓库 artifact attestation 绑定官方仓库身份）与受信固定摘要、平台架构及二进制名；全部通过后才写入临时文件并原子替换。
  3. 任何来源、签名、摘要、目标不符直接拒绝，不改动旧程序；保留现有版本比较逻辑。
- **回归验证：** `pkg/updater/updater_test.go`（httptest transport）与 `web/backend/api/update_test.go`：非法主机/仓库、伪造摘要、缺签名、错误二进制/平台被拒且旧文件不变；合法签名制品可升级；API 拒绝自定义 url/binary。

#### CH-01｜企业微信自建应用在回调认证前接受明文消息

- **复审：成立。** `pkg/channels/wecomapp/webhook.go:123-133` 的明文分支（`Encrypt` 为空）直接解析、`acknowledge` 并 `go handleInbound(msg)`，绕过 `:135-171` 的签名、解密与 CorpID 校验；`:197-207` 直接以报文 `FromUserName` 作为 `SenderID/chatID` 形成 direct 入站；`:256-263` 会发 thinking 占位；`pkg/channels/base.go:253-288` 白名单只比对自报 sender（空则全放行）。
- **整改方式：**
  1. 删除明文直通路径；所有回调必须完成 `msg_signature + timestamp + nonce + Encrypt` 验签 → AES 解密 → 校 `CorpID`（及 `ToUserName/AgentID` 与配置一致）→ 解析入站；缺字段或校验失败返回 4xx，不得先 ack 后验证。
  2. 增加 timestamp 时间窗与 MessageID/nonce 去重防重放；仅完整校验通过后才允许 thinking、媒体下载与 Agent 分发；白名单校验基于可信身份。
- **回归验证：** `pkg/channels/wecomapp/webhook_test.go`：无 Encrypt、错签名、错 CorpID、缺参数、过期 timestamp、重复 MsgId 均不产生入站且不发 thinking；正确加密签名请求正常入站；白名单拒绝未授权 FromUserName。

#### CH-02｜MaixCam 无设备身份，回复默认广播

- **复审：成立。** `pkg/channels/maixcam/maixcam.go:80-143` 接受任意 TCP 连接无认证；`:145-212` 使用固定 `SenderID:"maixcam"`、`chatID:"default"`，白名单只能匹配固定字面值；`:245-291` 的 `Send` 遍历 `clients` 广播，无按会话定向；配置仅 host/port（`pkg/config/config.go:739-742`）。
- **整改方式：**
  1. `MaixCamSettings` 增加每设备认证配置（可选新字段，保持旧 JSON 严格加载兼容）：设备 ID + 预共享密钥/HMAC challenge，或 TLS 客户端证书；连接先认证，失败立即断开且不加入 clients；维护 `conn→deviceID` 映射。
  2. `SenderID/ChatID/SessionKey` 与白名单统一使用认证 deviceID；`Send` 只写目标设备连接，缺失或多重匹配失败关闭；重复设备 ID 连接采用明确策略（拒绝或替换并断开旧连接）。
  3. 更新协议/配置文档与示例，不静默允许未认证设备。
- **回归验证：** `maixcam_test.go`：双设备隔离、回复只到目标；未认证/错密钥/非白名单设备既不能入站也不能收发；旧仅有 host/port 配置可加载；不再广播。

#### CH-03｜MQTT 的 TLS 跳过对端验证

- **复审：成立。** `pkg/channels/mqtt/mqtt.go:76-88` 第 83 行无条件 `opts.SetTLSConfig(&tls.Config{InsecureSkipVerify: true})`；`MQTTSettings`（`pkg/config/config.go:1036-1045`）无 TLS/CA 配置。
- **整改方式：**
  1. 删除 `InsecureSkipVerify: true`，TLS 默认验证证书链与主机名（`ServerName`）；`MQTTSettings` 增加可选自定义 CA/客户端证书字段（保留旧字段兼容），据此构建 `x509.CertPool`；只信任显式配置的 CA，不自动降级或忽略错误。
  2. 仅对明确 TLS scheme 启用 TLS；连接/验证失败返回错误。
- **回归验证：** `pkg/channels/mqtt/mqtt_test.go`：受信自签 CA 成功；未受信 CA、过期证书、主机名不匹配均失败且无降级；旧配置无 TLS 字段仍可加载；确认无 `InsecureSkipVerify` 代码路径。

#### CH-04｜同名渠道热更新可能注销新的出站 worker

- **复审：成立。** `pkg/channels/manager_channel.go:156-165` 同名变化同时进入 `removed` 与 `added`；`pkg/channels/manager.go:1973-2078` 先为旧名追加 `UnregisterChannel`，再启动新渠道写入 `m.workers[name]`，之后才把 `RegisterChannel` 追加到后面；异步按序执行时 `UnregisterChannel`（:2089-2103）关闭的是已替换的新 worker，随后 `RegisterChannel` 只加回 channel 不重建 worker；旧 worker 在被覆盖前未关闭，并存在异步 goroutine 竞态。行号准确。
- **整改方式：**
  1. `compareChannels` 区分 `added/removed/changed`；变更项按实例代次处理：保存旧 channel/worker 指针，候选新实例启动成功后再原子交换路由（worker map 带 generation 或闭包捕获旧指针），关闭并等待旧实例专属 worker 及其队列；候选失败保留旧代并返回错误。
  2. 去掉后台异步 defer 修改共享状态的做法，Reload 在锁保护下同步完成或等待；快速连续 Reload 串行化。
- **回归验证：** `pkg/channels/manager_test.go`：同名渠道替换后文本与媒体均可投递；旧 worker 被关闭且无 goroutine 泄漏；候选 Start 失败保留旧代；连续 Reload 无 panic/丢 worker。

#### REL-01｜高权限发布步骤把手动输入混入 shell 源码

- **复审：成立。** `.github/workflows/create-tag.yml:29-59` 将 `inputs.commit`/`inputs.tag` 直接拼入 shell；`.github/workflows/release.yml:106-127` 与 `.github/workflows/upload-tos.yml:22-49` 同样直接插值 tag，缺少输入与脚本分离。
- **整改方式：**
  1. 所有输入改为 step `env:` 传参，脚本内严格校验：tag 符合版本正则且为语义版本、commit 为完整 SHA 且对象类型为 commit、属于受保护 main/已批准 ref 且通过 CI；`run:` 中不得出现 `${{ inputs.* }}`；`git`/`gh` 参数使用 `--` 或安全引用。
  2. 按 job 阶段授予最小权限，发布使用受保护 environment；任何校验失败在创建 tag/上传前退出，无副作用。
- **回归验证：** `actionlint` 与 shell 夹具输入 `v1.0.0; touch pwned`、非法 SHA、未批准分支提交，断言前置校验失败且无 tag/push/上传；合法输入干跑通过。

#### REL-02｜草稿和预发行状态在创建发布后才应用

- **复审：成立。** `.goreleaser.yaml:167-175` 的 `release` 块无 `draft/prerelease/make_latest` 设置；`.github/workflows/release.yml:163-178` 先 `goreleaser release --clean` 创建正式 release，`:180-194` 才 `gh release edit --draft/--prerelease` 并补中文说明；勾选草稿/预发行时发布可能先公开或被稳定入口短暂选中。
- **整改方式：**
  1. 在创建阶段即应用目标 `draft`/`prerelease`（GoReleaser release 模板/CLI 参数按输入条件），并仅为稳定版设置 `make_latest`；先以草稿上传并校验制品、写入中文说明，成功后再有条件取消草稿成为正式发布。
  2. 失败/取消保持草稿或预发行状态，不更新稳定 `latest`；仅稳定语义版本可成为 latest。
- **回归验证：** 测试/干跑覆盖草稿/预发行失败与取消路径保持不公开、latest 不指向预发行、稳定版最终状态正确；普通预发行 tag 不进入稳定入口。

#### PRO-01｜主动投递目的地撤销不对运行中的 Gateway 生效

- **复审：成立。** `web/backend/api/proactive.go:75-158` 每个请求重新 `NewRegistryFromConfig` 读改写文件；`pkg/gateway/gateway.go:556-588` 启动时另建内存 Registry 并长期持有；`pkg/proactive/service.go:165-171` 发送只读该内存目标；`pkg/proactive/registry.go:143-254` 的 Create/Update/Delete 基于内存快照整文件重写，无跨进程锁/版本，并发会丢更新或复活已删记录。
- **整改方式：**
  1. 由运行中 Gateway 作为唯一绑定管理者：Dashboard CRUD 代理到 Gateway（与 `/api/proactive/send` 类似）；或 Registry 文件增加持久 `generation` 与跨进程文件锁，写操作先重读并 CAS/合并，冲突返回 409，禁止旧快照整写。
  2. `Service.Send/SendMedia` 发送前按最新代次重载/校验目标及撤销状态；目标缺失或已撤销 fail closed。
- **回归验证：** `pkg/proactive/registry_test.go` 双实例并发增删改与撤销无丢更新、不复活；API 新增后 Gateway 立即可见，删除/修改后下一次发送被拒绝；发送前校验撤销。

#### PRO-02｜心跳的合成身份可能把历史目的地误判为私聊

- **复审：成立（补充触发时序）。** `pkg/heartbeat/service.go:194-202,221-228` 先取主动候选再取 `state.GetLastChannel()`；`pkg/agent/agent_message.go:100-123` 带地址心跳硬编码 `ChatType:"direct"`、`SenderID:"heartbeat"`；`pkg/agent/agent.go:603-627` 对所有 `runAgentLoop`（含 `SessionKey:"heartbeat"`）无条件写回 `LastChannel/LastChatType`，会把原群聊覆盖为 direct；`pkg/agent/proactive_recall.go:384-393` 的 `proactiveChatAllowed` 只拒绝显式 group/guild/channel/room/public，空值/未知返回 true；`pkg/tools/integration/message.go:198-248` 使用合成上下文时受当前会话限制，但当前会话可能是历史群聊。同一轮心跳先取候选再读历史，误判主要出现在一次心跳写回之后；`NoHistory` 只限制历史加载，不是受众门禁。
- **整改方式：**
  1. 心跳使用独立、不可写回的“上次真实入站快照”（channel/chatID/chatType/domain/auth generation 同一原子快照）；`SessionKey=="heartbeat"` 禁止 `RecordLastChannel/RecordLastChatType` 与状态时间戳写回。
  2. 移除硬编码 `ChatType:"direct"`；合成上下文必须保留真实受众类型；`proactiveChatAllowed` 改为显式白名单（仅 `direct/private`），空/未知/群聊/公开一律 fail closed。
  3. 所有发送入口（自动回复、message 工具、主动 HTTP）共享同一受众、域、授权快照的复核与审计。
- **回归验证：** `pkg/agent/proactive_recall_test.go`、`pkg/heartbeat/service_test.go`：群聊成为最近会话后执行心跳，`LastChatType` 保持 group、不注入主动候选、消息工具不向群聊发送；未知/空 chatType 拒绝；批准的私有目标正常且只投递一次；合成上下文不能读取私聊记忆。

#### MEM-07｜结构校验失败仍可能报告还原已应用

- **复审：成立（按分支修正表述）。** 单库：`pkg/memstore/backup.go:569-637` 中 `verifyBackupContents`（:951-990）只查 schema_version/完整性和账本身份，不校验 v4 必需表/列/索引；`Open`（:572/:599）遇到缺对象只设 `pendingMigration`（`store.go:365-386`）；`readRestoreHealth`（:640-644）把错误/`SchemaReady=false` 只放进 `Health`，随后删除 `restore-pending.json`（:619）并返回 `Applied:true`（:624-637）。整机：`pkg/statebackup/restore.go:221-245,516-549` 在 `Open`/迁移失败时回滚，但 `RecoveryStatus` 的 `DomainRegistryOK=false`、`LedgerReady=false` 或仅有 pending 义务时只写 Health，仍清除 pending 并报 `Applied:true`。
- **整改方式：**
  1. 拆分“安装完成”与“结构有效/运行就绪”。结构错误（v4 必需对象/列/索引缺失、完整性失败、域结构异常、账本缺失/身份或结构损坏）必须按 MEM-06 回滚（单库 `rollbackInstall`、整机 `rollbackFull`），保留诊断与 pending 信息，返回失败，不写 `Applied:true`。
  2. 结构完好但存在可追踪的 pending/blocked intent 或 cleanup 义务：保留新账本与安装结果，报告 `Applied` 时必须携带 `Health.Ready=false` 与义务列表，恢复门禁继续阻断普通检索；不得机械丢弃最新账本。
  3. 应用前调用 `planV4().complete()` 等校验归档结构；`readRestoreHealth` 不得吞掉评估错误；统一单库/整机报告语义。
- **回归验证：** 构造缺 v4 必需表/列/域或坏账本的归档，断言还原失败并恢复原库、last-restore 非 Applied、检索拒绝；结构完好但含 pending intent/cleanup 的归档返回未就绪且义务可查、修复后恢复；损坏结构不开放普通检索。

### P2 复审与整改（36 项）

> P2 条目均已在 `d165d3e1` 源码核实；除 TOOL-02、MOD-05 为部分成立/需修正表述外，其余成立。下面给出修正点与实施/验证落点。

| 编号 | 复审结论与代码核实修正 | 整改方式与回归验证 |
| --- | --- | --- |
| **MEM-08｜过期清理租约仍可提交** | 成立。`pkg/memstore/jobs.go:107-151` 重领仅按 `state/lease_until`，`lease_owner` 固定为 `cleanup`，无逐次 token；`:154-211` 的 `CompleteJob/FailJob/BlockJob` 只按 `job_id` 更新；`pkg/memstore/ledger.go:613-621` 的 `SaveReceipts` 冲突更新对 `attempts` 取 MAX，却无条件覆盖 `state/reason_code/updated_at`。 | 每次领取生成唯一 lease token/attempt 代际，`leaseJob` 返回 token；新增续租 `RenewLease`；终态/中转写入加 `WHERE job_id=? AND state='running' AND lease_token=?`（或 attempts/fence 条件）并检查 `RowsAffected`，否则返回 `ErrLeaseLost`；`SaveReceipts` 增加 fence，旧 attempt 迟到回执拒绝或丢弃并报错，不得覆盖新回执。测试用可控时钟模拟 A 过期→B 重领→A 迟到终态/回执被拒，B 正常完成；续租后不被重领。 |
| **MEM-09｜整机归档无累计展开预算** | 成立。`pkg/statebackup/archive.go:374-394` 校验与 `restore.go:160` 应用都完整解压；`archive.go:424-522` 仅有单条目 8 GiB 与 manifest 2 MiB 上限，无累计字节/条目/路径长度限制；`:440-497` 所有非 manifest 条目写盘，`:498-500` 无上限读取尾随 gzip 数据，`:510-513` 只校验 manifest 文件未拒绝多余条目，`:519` 的 `mustReadFile(config.json)` 忽略错误并读入内存。 | 在 `extractArchive` 加入累计预算：条目数、总展开字节（按归档大小比例+硬上限）、路径长度/深度、`config.json` 专用大小上限；逐条目与尾部读取都受共享预算 LimitReader；先校验 manifest（路径前缀、无重复、数量/声明大小受限），解压后做实际条目与 `manifest.Files` 双向一致性校验，仅允许普通文件；失败清临时目录并在替换前拒绝；`VerifyArchive`/`RequestFullRestore`/`ApplyPendingFullRestore` 共用实现。测试超多条目、累计超限、尾随炸弹、多余/缺失/重复/越界路径、超大 config；断言无临时残留且正常归档可还原。 |
| **MSG-03｜停机不保证已入队消息得到处理** | 成立。`pkg/channels/manager.go:1436-1439` 先取消 `dispatchTask`，worker 共用 `dispatchCtx`（`:1302-1305`）；`runWorker`（:1529-1576）与 `runMediaWorker`（:1788-1801）在 `ctx.Done` 立即退出且不排空；`StopAll`（:1460-1479）等待的是立即退出的 worker。 | 拆分“停止接单”（先关 dispatcher/入站受理并等待退出、关闭队列）与“worker 排空”上下文；worker 使用独立带超时的排空上下文消费剩余项，进行中的重试/限流可完成或被限时中止；未确认项进入 outbox/明确失败或 unknown 记录，不得静默丢弃；最后停止渠道，重复停止幂等。测试已入队文本+媒体在停机期成功发送；阻塞超时时限时返回且未确认项有可核对终态。 |
| **MSG-04｜QQ 多附件部分成功后重发整条** | 成立。`pkg/channels/qq/qq.go:605-634` 后续附件上传/发送失败直接 `return nil, err`，丢弃先前成功的 `messageIDs`；`pkg/channels/manager.go:1840-1856` 对临时错误重试整个 `msg`（含全部 `Parts`），导致重复。 | `MediaPart`/发送请求携带稳定分片 ID/序号；QQ 返回逐 part 结构化结果（confirmed ID、failed、unknown）；Manager 只重试未确认 part，已确认 ID 记入幂等去重集，`sendUploadedMedia` 结果不明标 unknown 不重发整条；部分成功向上返回已确认 ID 与错误。测试 3 附件第 2 个临时失败后重试只发第 2/3 个、第 1 个不重复；unknown 不重发；聚合 ID 正确。 |
| **PRO-03｜心跳普通答复被静默、主动候选结算不可靠** | 成立。`pkg/gateway/gateway.go:1020-1034` 非 `HEARTBEAT_OK` 也返回 `tools.SilentResult`；`pkg/heartbeat/service.go:259-281` 见 Silent 即置 `ProactiveSilent`，否则 `sendResponse`；`pkg/agent/proactive_recall.go:296-308` 将 Silent 映射为 cancelled，`:125-142` 到期承诺去重键 `commitment:<id>` 在取消后永久阻挡重新调度；`heartbeat/service.go:404-426` 忽略 `PublishOutbound` 错误。 | 先修 PRO-02。Gateway 仅精确 `HEARTBEAT_OK` 静默；普通答复走带受众/授权校验的发送路径并返回实际确认结果；`sendResponse` 检查 `PublishOutbound` 错误及投递终态。结算区分无需发送/确认成功/确定失败/不确定：只有确认成功置 sent，仅显式 `HEARTBEAT_OK` 置 cancelled，失败/不确定保留候选资格并设有限重试（不因固定去重键永久锁死）。测试私有目标非 `HEARTBEAT_OK` 投递一次并 sent、`HEARTBEAT_OK` cancelled、发布失败保留重试后成功、群聊/未授权零发送。 |
| **PRO-04｜主动投递/会话镜像的停用不会热生效** | 成立。`pkg/gateway/gateway.go:556-589,621-632` 启动期按配置构建 Service/Registry/SessionSync，`:796-906` 的 `restartServices` 不重建主动投递或 SessionSync；`pkg/proactive/http.go:34-42,65-68,117-125` 将 `allowHTTP/enabled` 固化在 handler；`sessionsync.go:43-56` 固化镜像开关；`Service.Send` 不查配置启用状态。 | 将主动投递授权做成可热更新原子代次：`restartServices` 重建或原地原子更新 Proactive Service/Registry/SessionSync；HTTP handler 每请求读取当前配置代次检查 `enabled/allow_http`，关闭立即返回未启用；SessionSync 开关每次读取或原子替换，停用后撤销绑定并停止镜像；若坚持需重启，界面不得显示已生效并明确提示。测试重载关闭后 HTTP 拒绝、绑定会话不再镜像、重新启用立即生效。 |
| **PRO-05｜Evolution 冷路径未检查独立接收方** | 核心成立，表述需收敛：`pkg/agent/evolution_bridge.go:37-65,93-103` 只接收一个进程默认 provider，`resolvedEvolutionModelID` 取 `Agents.Defaults` 默认模型/Provider 默认模型；`:184-232` 将用户/最终文本写入 TurnCaseInput；`pkg/evolution/runtime.go:109-130,178-183,531-576`、`success_judge.go:66-115,127-137`、`pattern_clusterer.go:173,245`、`llm_draft_generator.go:67,142-160` 将摘要/最终输出发给该模型；记录无 AgentID/受众/来源标记；不经 `memory.allowed_chat_recipients` 检查。 | 在 `EvolutionConfig` 增加独立用途开关与接收方白名单（provider 或 provider/model），或明确绑定每个 Agent 自身 Provider/model；clusterer/generator/judge 每次外部调用前（含 fallback）检查授权，未授权走本地启发式或跳过；`LearningRecord` 增加 AgentID/受众/私密来源标记，私密或缺可信来源标记的记录在本地最小化或不评估。测试双 Provider 桩：未授权零请求；不同 Agent 配置不会被发往未授权默认 Provider；私密记录不外部调用。 |
| **MOD-02｜跨来源重定向可携带敏感自定义头** | 成立。`pkg/mcp/manager.go:47-62` 的 `headerTransport.RoundTrip` 每个请求重设全部配置头，`:378-385` 接入 http.Client；`pkg/providers/anthropic_messages/provider.go:65-67` 无 `CheckRedirect`，`:107-113` 设置 `X-API-Key`；`pkg/providers/httpapi/gemini_provider.go:158-165,212-228` 设置 `X-Goog-Api-Key`/自定义头且无 `CheckRedirect`；Go 默认只剥离标准敏感头。 | 凭据绑定初始来源（scheme+host+port）；`CheckRedirect` 对跨来源或 HTTPS 降级默认拒绝、同源可放行；MCP `headerTransport` 仅在目标与配置来源一致时注入头（或客户端层面拒绝跨源）；Anthropic/Gemini 使用带该 `CheckRedirect` 的专用 client，保留自定义 base URL 同源场景。测试 302 到另一端口/主机/降级/多跳时第二来源零敏感头，同源正常。 |
| **MOD-03｜父请求超时污染模型冷却** | 成立。`pkg/providers/fallback.go:221-230` 只对 `context.Canceled` 短路，`:232-267` 对 `DeadlineExceeded` 分类并 `cooldown.MarkFailure`；`pkg/providers/error_classifier.go:171-178` 将父 deadline 记超时；后续请求可能跳过健康模型。 | 候选返回错误后先检查 `ctx.Err()`；父上下文已取消/超时则记录尝试并直接返回 `ctx.Err()`，不标记冷却、不尝试后续候选（避免 `FallbackExhaustedError` 掩盖父错误）；父仍有效时的上游真实超时保留现有分类/冷却；必要时为候选派生独立超时避免混淆。测试父超时不冷却且不跳过健康模型、父取消同理、父有效下上游超时仍冷却、成功清除冷却。 |
| **MOD-04｜MCP 关闭与调用登记竞态** | 成立。`pkg/mcp/manager.go:507-532` 的 `CallTool` 在 `RLock` 下检查 closed 后 `wg.Add(1)`（:525）；`Close` :667-676 先 `closed.Swap(true)` 立即 `wg.Wait()`，未与登记同锁，存在 Wait 先于 Add 的竞态；`Close` 无取消/超时等待。 | `CallTool` 在同一 `RLock` 临界区完成 closed 检查与 `wg.Add(1)`；`Close` 在 `Lock` 内设 closed 后解锁再 `Wait`，保证已登记调用均先于关闭，后续新调用被拒；为关闭提供取消或最大等待策略（`Close(ctx)`/超时返回明确错误），避免无 deadline 调用永久拖住关闭；不在持锁下 Wait，防止与 reconnect 死锁。测试阻塞 `CallTool` 并发 `Close`（-race 多轮）、关闭后新调用拒绝、无 Add/Wait 竞态与 goroutine 泄漏。 |
| **MED-01｜图片完整解码前不限制像素** | 成立。`pkg/tools/fs/load_image.go:116-145` 只按源文件字节限制并登记 MediaStore；`pkg/media/image_policy.go:17-35` 仅在字节超 `maxBytes` 时 `image.Decode`，且完整解码后才缩放；字节未超限的原图从不查像素；`pkg/agent/agent_media.go:161-195` 的累计预算在解码之后；默认源文件上限 30 MiB 可容纳像素炸弹。 | 在 `image_input_policy.prepare`/`PrepareModelImage` 先用 `image.DecodeConfig` 读取尺寸，校验宽高与总像素上限（如 40MP 或配置项）及累计像素预算，超限直接拒绝、不回退原图；未知尺寸格式失败关闭或仅白名单；将每轮/累计预算检查前移到 `prepare` 前并传入剩余预算。测试小文件大 IHDR（如 50000×50000）拒绝且不完整解码、边界尺寸可用、损坏拒绝、超字节图正常缩放、累计预算在解码前触发。 |
| **MED-02｜ASR 音频、并发和转录日志缺少约束** | 成立。`pkg/channels/discord/voice.go:264-313` 在发送者白名单后持续发布音频块；`pkg/audio/asr/agent.go:19-62` 的累加器无字节/时长上限，`:114-149` 每会话写 `os.TempDir()` 文件，`:165-186` 每段直接 `go processUtterance` 无界并发，`:188-209` 无超时且 `:209` 以 Info 记录完整转录正文。 | `speechAccumulator` 增加时长与字节双上限，超限关闭该段/丢弃并记录原因；临时目录权限受限且所有退出路径清理；限制活跃 session 数；用固定 worker 池 + 有界队列替代每次起 goroutine，队列满不阻塞音频消费、拒绝并计数；单次转录派生超时上下文；日志只记录文件/长度/时长/哈希，不写正文。测试超限截断/拒绝、最大并发有界、队列满与取消清理、正常音频可转录、日志不含正文。 |
| **MED-03｜TTS 以文件前缀代替真正的 MP3 校验** | 成立。`pkg/audio/tts/mimo_tts.go:354-364` 的 `validateMP3Audio` 只检查长度≥4 且 `ID3` 或首两字节 `0xFF 0xE0` 掩码，不校验 ID3 长度、MPEG 帧头/帧长/完整帧；调用点 MiMo `:308-310`、Qwen `qwen_tts.go:187-189`、Voice Studio `voice_studio.go:195-197`，通过后经 `tts.go:257-301` 入缓存/投递。 | 实现真正的 MP3 结构校验：解析 ID3v2（synchsafe 边界）与 ID3v1，定位首个 MPEG 同步帧并校验版本/Layer/bitrate/sample rate/channel mode/padding/帧长，连续校验完整帧，支持 CBR 与 Xing/Info/VBRI 的 VBR 头，拒绝仅 ID3、伪造 `0xFF 0xE0`、截断帧与无完整帧数据；可将 `pkg/channels/qq/audio_duration.go:251-437` 解析抽到 `pkg/audio` 共享，避免重复；三家 Provider 校验失败不入 MediaStore、不投递；不引入隐式转码或 SILK。测试合法 CBR/VBR+ID3、伪造前缀、截断、非法字段，及三 Provider 对坏数据失败且无缓存/投递。 |
| **MED-04｜媒体 TTL 可删除刚登记引用的文件** | 成立。`pkg/media/store.go:129-159` 在加锁前 `os.Stat`，锁内登记；`ReleaseAll`（:190-224）与 `CleanExpired`（:229-278）锁内移除映射、解锁后 `os.Remove`；旧清理与同路径重登记交错会删除新引用；路径未规范化；`cleanExpiredOrphans` 同样受影响。 | 规范化路径（Clean/Abs，统一符号链接策略）作为 refs/pathStates/孤儿扫描同一 key；将存在性检查与登记放入同一锁临界区；删除与登记串行化：锁内 unlink，或锁内原子重命名到隔离名并记录 deleting/generation 状态阻止同路径在删除期间成功登记；`ReleaseAll`/`CleanExpired` 阶段二与 `Store` 保持互斥。测试在清理解锁与删除间注入屏障并发 `Store`：要么登记失败，要么成功引用文件可读；未引用过期文件仍回收、别名路径正确。 |
| **MED-05｜TTS 二次下载缺少网络目的地约束** | 成立（闭合行 `qwen_tts.go:199-247`）。`downloadTTSAudio` 只校验 scheme/host/user、重定向次数/协议/host，使用默认 http.Client（:214-228），不拦截私网/回环/链路本地/元数据地址，也无拨号时 IP 校验；`voice_studio.go:176-203` 复用；现有 `pkg/utils/http_guard.go:76-112,131-197` 的 `CreateSafeHTTPClient`/`NewSafeDialContext` 未使用，GET 未携带认证头。 | 改用 `utils.CreateSafeHTTPClient`：默认 `AllowPrivateHosts=false`，初始 URL 经 `ValidateSafeHTTPURL`，重定向每跳与拨号 IP 都校验，私网自托管经显式配置白名单/授权；保留大小上限、超时与无凭据请求；Qwen 与 Voice Studio 共用。测试默认拒绝 127.0.0.1/localhost/169.254.169.254/RFC1918/解析到私网域名、重定向到私网、非 http(s)；显式白名单与正常公网桩成功且大小/超时仍生效。 |
| **CH-05｜USB 通知可向最近群聊显示序列号** | 成立。默认关闭（`pkg/config/defaults.go:522-525`）；启用后 `pkg/agent/agent.go:603-627` 不区分 chat 类型记录 `LastChannel`；`pkg/devices/service.go:108-143` 直接用 `state.GetLastChannel()` 发布，不复核 `LastChatType`/私有性或 `PublishOutbound` 错误；`pkg/devices/events/events.go:39-56` 直接输出 `Serial`，无目的地时 Debug 日志也含 `FormatMessage`。 | `DevicesConfig` 增加显式批准的私有通知目的地（channel/chatID）；发送前校验目的地为私有且授权，并检查 `PublishOutbound` 结果；无配置/群聊/不明确受众 fail closed。事件序列号默认脱敏（仅保留必要末位或显式开启），日志不记录原值。测试群聊/无配置/非私有均不投递，私有目的地投递且只到该目标，默认输出/日志无完整序列号。 |
| **CH-06｜别名渠道仅换凭据时漏热更新** | 成立。`pkg/channels/manager_channel.go:26-56` 的 `toChannelHashes` 用 map key 调用 `hiddenValues`，后者按字面 key（telegram/discord/line 等）switch，别名 key（如 `my_tg` + `Type=telegram`）不匹配而漏掉凭据；`pkg/config/config_channel.go:313-331` 与 `SecureString.MarshalJSON`（`config_struct.go:105,237-238`）输出 `[NOT_HERE]`，普通序列化不含真实凭据；`InitChannelList`（`config_channel.go:805-835`）允许 key 与 Type 不同。 | 按声明类型 `bc.Type`（或解码后的 settings 类型）提取凭据字段；将凭据值做 HMAC/SHA-256 后混入指纹（不写日志/不落明文）或对类型化配置做规范化 JSON；覆盖所有渠道类型、别名与同类型多实例独立计算。测试标准名、别名、同类双实例仅换 token/secret/password 时对应哈希变化且仅该实例进入 changed；未改哈希稳定且不泄露密钥。 |
| **CH-07｜Email 发件白名单缺本地可信来源绑定** | 成立（条件表述准确）。`pkg/channels/email/parse.go:45-68` 仅从 RFC822 `From` 解析地址，不验 `Authentication-Results`/DKIM/SPF/DMARC 或信封发件人；`pkg/channels/email/email.go:212-250` 以 `parsed.From` 构造 `SenderInfo`/`ChatID=from`/`ChatType=direct`；`pkg/channels/base.go:253-288` 的 `allow_from` 只比自报 sender（空则放行）。 | 引入可验证来源：解析可信 `authserv-id` 的 `Authentication-Results` 且要求 DMARC/DKIM/SPF 对齐通过，或本地验证 DKIM/DMARC；无法证明时不进入私聊受信会话/自动记忆，按策略丢弃或标记不可信；`allow_from` 基于验证后的规范地址并建议非空；区分展示名与实际地址。测试伪造 From（无认证头/失败/错误 authserv-id/对齐失败）不触发私聊/Agent/记忆，认证通过且白名单允许才入站。 |
| **CH-08｜LINE 被误认支持实际图片/语音** | 成立。`pkg/agent/agent_init.go:577-634` 的 `voiceChannelGate`/`imageChannelGate` 只查开关与 `channels.MediaSender`；`pkg/channels/line/line.go:509-542` 的 `SendMedia` 仅发 caption 文本占位并返回 nil，`:624-627` 声明 `VoiceCapabilities{ASR:true,TTS:true}`；`pkg/channels/capabilities.go:37-59` 只凭 `MediaSender` 推断 `CapabilityMedia`，但两个 gate 未查 capability；`send_image.go:165-182`/`tts_send.go:110-125` 会在门禁后消耗搜索/下载/TTS。 | 建立逐媒体能力契约（复用/扩展 `CapabilityImage/Voice/File`），宿主 gate 与 Dashboard/UI 读取同一能力集：`imageChannelGate` 要求 `CapabilityImage`，`voiceChannelGate` 要求 `CapabilityVoice`，在外部调用前拒绝；LINE 明确声明仅文本占位、不支持实际图片/语音（或独立 caption-only 能力），`SendMedia` 对不支持媒体返回明确错误而非伪装成功；真实媒体渠道补齐声明。测试 LINE 调用在搜索/下载/合成前被拒（零外部调用）、真实渠道正常、能力映射与 gate 一致。 |
| **CFG-02｜停用 MCP 可编辑但保存丢草稿** | 成立。`web/frontend/src/components/config/config-sections.tsx:815-831,884-900` 停用服务器时仍可编辑 headers/env；`config-page.tsx:476` `shouldValidateServer = server.enabled`，`:514-520`/`:550-556` 停用时改用 `baselineHeaders/baselineEnv`，与 `buildStringMapMergePatch`（:60-73）产生旧值，编辑被丢弃。 | 将编辑持久化与启用校验分离：无论 `enabled` 与否都解析并提交 `headersText`/`envText` 的 merge patch；仅 `enabled` 时校验 URL/命令/字段格式；JSON 非法时明确报错而非静默回退。测试停用状态增删键保存重读一致且不启动 MCP；`pnpm run lint`/`build` 通过。 |
| **CFG-03｜清空温度不会恢复默认** | 成立（提示行号为 `zh.json:968-969`，空值解析在 `config-page.tsx:337-342`）。`zh.json` 说明留空使用 Provider 默认；空字符串解析为 `undefined` 经 `JSON.stringify`（`web/frontend/src/api/channels.ts:112-119`）省略字段；`web/backend/api/config.go:496-505` 只有 `null` 才删除键；`pkg/config/config.go:569` 为 `*float64`，默认 nil。 | 空白且基线存在温度时提交 `temperature: null`，显式 `0` 保留数字；沿用后端既有 mergeMap 删除语义；保存后前端基线同步为空白。测试 PATCH `null` 后重读无字段、`0` 保留、非零更新；前端手工验证留空保存后重开为空。 |
| **CFG-04｜工具、渠道和语音保存可能互相覆盖** | 成立，范围更广。`web/backend/api/tools.go:305-349` 无 `configMu` 直接 `SaveConfig`（`:690` web-search 保存点也无锁）；`channels.go:168-223,238-256` 有锁；`config.go:135-232` 的 PATCH/PUT 也未加锁；`pkg/config/config.go:2439-2467` 先写 `.security.yml`（`security.go:213-222`）再原子写 config.json，无配对事务/回滚，可能部分失败造成元数据与秘密代次不一致。 | 统一配置写门面（进程锁 + 跨进程文件锁/版本比较），所有 API 写入口（config/tools/channels/voice/models/approval/proactive/group_history 等）在同一临界区完成 load→merge→validate→save；冲突返回 409 不静默覆盖；两文件先暂存+fsync 再改名，第二次失败恢复第一份或通过备份日志回滚，保持 0600。测试并发保存不丢字段或明确冲突、第二文件失败后两文件一致、权限 0600。 |
| **CFG-05｜重载可能漏掉最终配置代** | 成立。`pkg/gateway/gateway.go:302-307` watcher 仅 `HotReload` 开启时运行（默认 false，`pkg/config/defaults.go:295`）；`:908-958` 先推进 `lastModTime/lastSize` 再 LoadConfig，失败不重试；`:954-958` 单槽非阻塞投递可丢；`:320-323` reload 进行中跳过新配置且不补读；manual（:328-346）与 watcher 竞争；只观察 configPath 不看 `.security.yml`。 | 以配置内容哈希/递增代次实现 latest-wins；成功应用后才推进基线；忙时保留最新待处理代并在完成后重读；手动与 watcher 共用锁/代次；观察主配置与安全文件（或复合哈希）；失败保留可重试状态。测试快速连改、非法后修复、只改安全文件、手动与 watcher 并发，断言最终代生效或明确报错。 |
| **CFG-06｜重载中途失败可保留半套新服务** | 成立。`pkg/gateway/gateway.go:743-781` 先停旧服务再建 provider，失败仅尝试重启旧服务；`:763-778` 已切换 Agent/Provider 后调用 `restartServices`（:815-864）逐项启停，任一步错误直接返回、无回滚；`pkg/channels/manager.go:2019-2037` 渠道 Start 失败仅日志继续；device 失败仅告警（:880-884）。 | 先验证候选配置、创建候选 Provider/Agent 与可回滚辅助服务/渠道，全部成功后再原子按代切换；任一步失败清理候选并保留旧服务；`ChannelManager.Reload` 阶段化，候选启动失败返回错误/恢复旧渠道或暴露明确降级状态，使健康状态与实际能力一致。测试在各阶段注入失败仍保留旧配置/旧服务，成功路径整套切换。 |
| **UI-01｜记忆修复可显示旧预览、提交新筛选** | 成立。`web/frontend/src/components/memory/memory-page.tsx:1781-1799` 筛选变更清 preview 但 `previewRepair` 无请求序号/取消，晚到响应仍 `setPreview`；`:1801-1816` 的 `applyRepair` 只查 `preview.count` 且提交当前 `filter`；后端 `web/backend/api/memory.go:1524-1562` 预览与执行各自接收 filter，无快照/版本校验。 | 响应绑定请求序号 + filter 快照 + revision，筛选或序号变化丢弃旧响应；提交携带已预览 filter 指纹/预期计数，服务端在备份和事务前校验，不匹配返回 409；执行中禁用筛选/按钮或提示重新预览。测试晚到 A 不能提交 B，服务端不匹配在副作用前拒绝。 |
| **UI-02｜Instructions 读失败后可全量覆盖预设** | 成立。`web/frontend/src/components/instructions/instructions-page.tsx:116-143` 读取失败只设 error 并结束 loading（catch 在 129-139）；`:222-230` 仅 loading 阻断渲染，`:232` 后可编辑；`handleSave`（:187-214）不检查加载错误；`EMPTY_DOCUMENT`（:31-35）校验通过；`web/backend/api/instructions.go:27-53` 读失败 500，`:58-87` 全量替换无版本条件。 | 前端维护 `loading/ready/loadFailed`，失败禁编辑/保存并提供重试，区分缺文件空文档与读取错误；后端 GET 返回 revision（内容哈希/版本），PUT 要求 If-Match/expected revision，不符返回 409/412，比较后原子保存。测试损坏文件 GET 失败、正确 revision 保存成功、过期/缺失拒绝且原文件不变；前端手工验证首获失败不能 PUT。 |
| **UI-03｜晚到历史可覆盖最后一次切换** | 成立。`web/frontend/src/features/chat/controller.ts:398-423` 的 `switchChatSession` 在 `await loadSessionMessages` 后无条件 `disconnectChatInternal`、`setActiveSessionId`、写 store、`connectChat`，无取消/代次检查；`:425-443` 新建也不使在途历史失效；已有 `connectionGeneration`（:32）未用于历史请求，`activeSessionIdRef`（:28,80-82）可被晚到响应改写。 | 新建/切换共用会话切换代次或 AbortController，请求前递增并捕获代次；await 后仅当代次仍为当前且目标仍活动时更新 `activeSessionIdRef`/store/连接；晚到错误也不影响新会话；发送与连接读取同一当前会话。测试 A→B 逆序应答与在途新建后旧历史返回，活动会话、渲染和发送目标均为最后选择。 |
| **UI-04｜Cron 仅改名也会改变下次触发** | 成立。`web/frontend/src/components/cron/cron-page.tsx:83-103` 的 `draftFromJob` 把 `at` 格式化到分钟、丢弃 `tz`、`everyMs` 经秒取整；`:209-230` 的 `buildInput` 每次重建 schedule；`:244-260` 保存无论是否改调度都提交 `schedule`；`web/backend/api/cron.go:203-210` 带 schedule 时覆盖并重设 `DeleteAfterRun`；`pkg/cron/service.go:618-639` 启用且 `!sameSchedule` 时重算 `NextRunAtMS`（:666-672 比较含 TZ，但 :354-389 计算未使用 TZ）。 | 草稿保留原始精确 schedule（含 TZ/原始 atMs/everyMs）并跟踪“调度是否被编辑”；仅用户修改调度字段时提交 `schedule`，否则 PATCH 省略该字段保留 schedule、DeleteAfterRun、NextRunAtMS；编辑时保留未改精度/TZ 或明确提示重算。测试带亚秒 atMs、毫秒 everyMs、tz 的任务仅改名后三字段不变，改调度才重算。 |
| **CLI-01｜重新 onboard 会覆盖工作区定制** | 成立。`cmd/picoclaw/internal/onboard/helpers.go:64-83` 配置存在仍调用 `createWorkspaceTemplates`；`:148-196` 遍历嵌入模板直接 `os.WriteFile`（:188）覆盖同名文件，仅跳过 `AGENTS.md`/`IDENTITY.md`，会覆盖 `AGENT.md`/`SOUL.md`/`USER.md`/`memory/MEMORY.md` 与 skills；`pkg/agent/definition.go:80-106` 优先读 `AGENT.md`（:83-96），仅在缺失时回退 `AGENTS.md`（:98-106）。 | 模板复制只创建不存在的文件（`O_CREATE` + `O_EXCL` 或原子创建），仅补缺目录/文件；若存在旧 `AGENTS.md` 且无 `AGENT.md`，不生成新 `AGENT.md` 或提供明确迁移策略，保持旧定义生效；重置覆盖需单独显式确认并备份。测试临时工作区预置自定义模板、skills 与仅 `AGENTS.md` 场景，重复 onboard 后用户文件和生效定义不变；显式重置才覆盖。 |
| **TOOL-01｜Cron 创建分两次提交** | 成立。`pkg/tools/cron.go:329-362` 先 `AddJob` 创建默认 `agent_turn` payload，再 `UpdateJob` 补 `ChatType/Command/Deliver`；`pkg/cron/service.go:562-603` 的 `AddJob` 保存失败时内存已追加未回滚且 `notify` 在后；`:618-643` 的 `UpdateJob` 先替换内存并 `notify` 再 `saveStoreUnsafe`，保存失败时内存与磁盘不一致且通知早于持久化。 | 提供一次性完整创建接口（如 `AddJobWithPayload(job)` 或由 Tool 构造完整 `CronJob` 调用扩展 `AddJob`），同一锁内构造完整 payload/NextRunAt/DeleteAfterRun，单次原子持久化成功后才替换内存并 `notify`；`AddJob`/`UpdateJob` 统一“副本修改→持久化成功→替换内存→通知”，失败保持旧状态；Tool 移除先建后改路径。测试保存失败无新任务/无通知、极小 at_seconds 执行看到完整配置。 |
| **TOOL-02｜ClawHub 解压缺累计资源上限** | **部分成立/需修正：** 资源预算缺失成立；压缩体限额实际在 `pkg/skills/clawhub_registry.go:368-415`（限 `maxZipSize`，模型报告引用 315-324 是解压调用与 defer 删除临时文件）；`pkg/utils/zip.go:18-76` 的 `ExtractZipFile` 无 context、无全包条目/累计字节预算，仅路径/符号链接与单条目 5 MiB（:79-120）限制；半成品方面 `pkg/tools/integration/skills_install.go:114-182` 的 `DownloadAndInstall` 错误路径会清理并恢复旧安装，但解压直接写最终目录，进程崩溃/被杀或直接调用 `ExtractZipFile` 仍会留半成品。 | 解压器增加 context 与预算选项：总展开字节、条目数、单条目、路径元数据上限；先做清单预检（条目数/声明大小/路径/链接），解压时按实际写入计数并分块检查取消，声明不可信时以实际写入失败关闭；在目标同文件系统的 staging 目录解压，校验后原子切换旧目录（保留 backup），失败/取消清理 staging 并恢复旧安装；`DownloadAndInstall` 传递 ctx。测试累计/条目/压缩炸弹（头小实大）、取消、路径穿越/链接仍拒绝、非法归档后旧安装完整且无残留、合法归档正常。 |
| **TOOL-03｜文件不覆盖模式不原子** | 成立。`pkg/tools/fs/filesystem.go:956-993` 在 `overwrite=false` 时先 `Open` 探测存在（:969-987），成功分支未关闭返回的 `fs.File`（:970）泄漏句柄，非 `IsNotExist` 错误（如权限拒绝）也继续写；`WriteFile`（:1152-1203）用临时文件+`root.Rename` 覆盖，`hostFs`（:1084-1088、`pkg/fileutil/file.go:52-119`）与白名单路径同样受影响，探测与 rename 间竞争可覆盖新文件。 | 在 `fileSystem` 接口增加原子 no-replace 写（或 `WriteFile(..., noReplace)`），由 `WriteFileTool` 透传 `overwrite`，不在 Tool 层先探测；实现原子不覆盖发布（POSIX `link(temp,target)` 遇 `EEXIST` 清理临时，或 `renameat2(RENAME_NOREPLACE)`，不支持时可 `O_CREATE` + `O_EXCL` 占位并失败清理；沙箱 `os.Root` 用对应不覆盖原语或锁协调）；用 `errors.Is(err, fs.ErrNotExist)` 区分不存在与其他错误；`overwrite=true` 保留原子替换。测试并发双写恰好一个成功、已有文件内容不变、权限错误不降级、无 fd 泄漏，覆盖 host/sandbox/whitelist 三后端。 |
| **REL-03｜TOS `latest` 无稳定版和前进约束** | 成立。`.github/workflows/release.yml:196-203` 仅按 `upload_tos` 条件调用；`.github/workflows/upload-tos.yml:3-15` 可直接 dispatch；`:35-49` 直接 `aws s3 sync ... latest/ --delete`，不检查稳定/预发行、版本先后或并发锁。 | 上传前验证目标为稳定非预发行且版本高于当前 `latest` 指针；制品先上传到不可变版本前缀并校验摘要/大小/完整性，再通过临时前缀+原子切换或指针清单串行更新 `latest`（job 加 `concurrency` 互斥）；旧版、预发行、失败、并发不触碰现行指针。测试旧版补传/预发行/直接 dispatch/并发/中断下 latest 不变，合法新稳定版完整后切换。 |
| **REL-04｜Docker 镜像链与部署文档不一致** | 成立并补充：`.github/workflows/docker-build.yml:3-9` 仅 `workflow_call` 且全仓无调用方，`:63-76` 未指定 `file`，仓库根无 Dockerfile（会构建失败）；`docker/docker-compose.yml:46-64` 默认 `image: docker.io/sipeed/picoclaw:launcher` 且文档 `docs/guides/docker.md:66`/`site/docs/docker.md:68` 指示 `docker compose pull`；虽然 Compose 也定义了本地 `build` 上下文（`up --build` 可构建本仓），但 pull/默认镜像路径会运行上游可变标签。 | 明确 fork 构建链：workflow 指定实际 `file`（`docker/Dockerfile`/`Dockerfile.launcher`）并接入发布调用方或移除死流程；Compose/文档固定 fork 不可变版本标签或摘要，或明确本地 build 为主路径；构建注入版本/提交标识，部署后核验核心与 Launcher 标识；CI 增加两个 Dockerfile 构建与 compose 配置检查，部署演练核对。 |
| **REL-05｜MaixCam 安装器在制品齐全前删除旧安装** | 成立。`site/static/scripts/maixcam/install_picoclaw.py:71-87` 先删除 `/opt/picoclaw`（:72-75）再解压（:77-78），随后要求 `picoclaw-launcher-tui`（:80-81）；`.goreleaser.yaml:17-95` 只构建 `picoclaw` 与 `picoclaw-launcher`，`nfpms`（:128-153）也只有这两个；另 `:44-57` 下载固定 `releases/latest` 无校验和。 | 对齐制品清单：要么在 GoReleaser 增加 TUI 并纳入归档/包，要么移除必需 TUI 检查；安装器固定可信仓库/版本，校验摘要/签名，先下载解压到暂存目录校验全部必需二进制与版本，再原子切换旧安装，失败保留旧版可运行并清理暂存。测试合法归档成功、缺 TUI/损坏/校验失败时旧 `/opt/picoclaw` 与 `/usr/bin` 链接不变、篡改被拒。 |
| **REL-06｜文档发布门禁不阻断断链，Node 声明偏低** | 成立（锁文件行号修正为 `site/package-lock.json:3508-3510`）。`site/docusaurus.config.js:20-25` 将 `onBrokenLinks`/`onBrokenMarkdownLinks` 设为 `warn`；PR/Release/Pages workflow 执行 `npm run build` 但 warn 不阻断；`site/package.json:43-45` `engines.node >=18.0`，锁定依赖要求 `>=20`；CI 实际用 Node 22/24。 | 两语言断链均配置为 `throw`/error 使 CI 失败；`site/package.json` engines 对齐锁定依赖最低要求（至少 `>=20`，建议与 CI 的 22 对齐）；在声明最低 Node 下用 `npm ci` + `npm run build` 验证；CI 增加故意断链验证两语言失败与最低版本构建。 |

### P3 复审与整改（8 项）

| 编号 | 复审结论与代码核实修正 | 整改方式与回归验证 |
| --- | --- | --- |
| **UI-05｜长会话全量取回并挂载** | 成立（行号修正为 `web/backend/api/session.go:943-958`）。API 直接返回整段 `sess.Messages`；`web/frontend/src/components/chat/chat-page.tsx:406-433` 遍历渲染全部消息，无分页/窗口化。 | 会话历史 API 增加游标/limit 分页（按消息序号或时间+Cursor，返回 `hasMore/nextCursor`），兼容旧调用或同步前端；前端仅渲染最近 N 条窗口，滚到顶部按游标加载更早并去重，切换/流式追加保持滚动位置与不丢不重。测试分页边界/空会话/游标稳定性；长历史首屏响应字节和 DOM 节点有界。 |
| **I18N-01｜三种 Dashboard 语言缺翻译** | 成立。`web/frontend/src/i18n/index.ts:31-48` 五语言资源以 `en` fallback；实测 `en`/`zh` 各 1379 叶键无缺失，`bn-in` 缺 48、`cs` 缺 49、`pt-br` 缺 47（含各 27 个 `pages.instructions.*` 及 QQ/语音/聊天/导航键）；示例系统提示词段 `en.json:1132-1154` 准确。 | 补齐 `bn-in.json`/`cs.json`/`pt-br.json` 全部缺失键，保持插值占位符与复数类别和 `en` 一致；增加零依赖 CI 校验脚本（放 `web/frontend/scripts`）比对五语言键集合、占位符集合、复数后缀，缺键/占位符差异使 CI 失败；人工切换五语言核对系统提示词、渠道和新增页面无意外回退；`pnpm run lint`/`build` 通过。 |
| **DOC-01｜Echo 示例的认证和配置格式过时** | 成立。`examples/pico-echo-server/README.md:20-24` 称支持 `?token=` 查询凭据，`:33-45` 的 `pico_client` 示例为旧扁平结构且无 `type/settings`；`main.go:43-50` 仅认 `Authorization: Bearer`，顶部 `:9` 注释也保留旧 query 写法；`config/config.example.json:387-397` 已是 `type/settings` 嵌套结构。 | README 改为仅 Bearer 头认证并对齐 `channel_list` 下 `type: "pico_client"` + `settings: {url, token, session_id, ...}` 示例；修正 `main.go` 顶部注释；不新增 URL 认证。增加无秘密 fixture 的严格配置加载与协议测试：带 Bearer 成功、仅 query token 返回 401、示例结构无未知字段。 |
| **DOC-02｜Cron 中文参考写错默认值** | 成立，范围需收敛：仅 `docs/reference/tools_configuration.zh.md:452-455` 将 `allow_command` 默认写成 `false` 且缺 `enabled`/`command_allowed_remotes`；`pkg/config/defaults.go:396-402` 为 `true`；`docs/reference/cron.md:113-135` 正确说明 `false` 非硬禁用、`command_confirm: true` 仍可创建及渠道限制；仓库英文表 `tools_configuration.md:496` 与站点中文 `configuration/tools.md:335`、`cron.md:100,116` 已正确。 | 将中文表默认值改为 `true`，按英文/站点补齐 `enabled`、`command_allowed_remotes` 并说明 `false` 非硬禁用及命令渠道门禁；检查其他中文镜像无同类漂移。`make lint-docs`，行为测试验证省略字段默认 true、显式 false 可加载且与 `cron.md` 一致。 |
| **MED-06｜语音页手动清理扩大至 `.silk`** | 成立。`pkg/media/cache.go:23-33` 的 `isTTSCacheFile` 同时匹配 `.mp3` 与 `.silk`，`:47-51` 注释/实现和 `:51-96` 清理均如此；同一谓词用于后台孤儿清理 `pkg/media/store.go:280-284`；测试 `cache_test.go:23-52` 断言删除 `tts-old.silk`；`AGENTS.md:244` 与 `docs/guides/voice.zh.md:187-189` 只允许过期 `tts-*.mp3`。 | 将 `isTTSCacheFile` 限定为 `.mp3` 普通文件并同步注释/文档；手动清理与后台孤儿清理共用仅匹配 `tts-*.mp3` 的谓词；不恢复任何 SILK 路径。测试旧 `tts-*.mp3` 被删，新/旧 `.silk`、新 MP3、目录、符号链接、其他扩展名均保留且不计入 `RemovedFiles/FreedBytes`；孤儿清理同样不删 `.silk`。 |
| **MED-07｜TTS 探测接口回显上游错误正文** | 成立。`pkg/audio/tts/qwen_tts.go:164-166`、`mimo_tts.go:276-278`、`voice_studio.go:172-174` 将 `truncateDiagnostic(body)`（`mimo_tts.go:345-352`，仅截断 2048 字节非脱敏）拼入错误；`web/backend/api/voice.go:240-255` 经 `http.Error` 回显 `synthErr.Error()`。 | 定义共享类型化 `TTSHTTPError{Provider, StatusCode, Category, RequestID}`，`Error()` 只含提供方、状态、分类（鉴权/限额/暂时故障/请求错误）和可关联请求 ID，不回显上游正文；移除错误路径的 `truncateDiagnostic`；日志仅记录状态、分类、请求 ID 与长度/哈希；`voice.go` 按错误类型映射 HTTP 状态/响应并保持 401/403、429、5xx 区分。测试上游 401/429/500 正文含示例秘密时，错误、API 响应和日志均不含秘密且类别可区分。 |
| **MOD-05｜Codex CLI 扫描失败缺少明确终态** | **部分成立/表述需修正：** `pkg/providers/cli/codex_cli_provider.go:166-226` 未检查 `scanner.Err()`，`bufio.NewScanner`（:171）默认 64 KiB 行上限可静默停止并丢弃后续行；`Chat` 在 `:57-59` 先完整缓冲 stdout、`:63` 进程结束后再解析，不存在流式读取中断。真实问题另有：`:206-208` 已有 `contentParts` 时忽略 `error/turn.failed`（`lastError`）并返回固定 `finishReason="stop"`（:215-226）；`:68-73` 只要有 stdout 且解析无错就忽略非零退出；现有 `codex_cli_provider_test.go:164-178` 允许该部分成功行为。 | 解析改用 `json.Decoder` 或显式调大 `scanner.Buffer` 并在循环后检查 `scanner.Err()`，超长/读取错误返回错误并保留明确标记的部分结果；记录 `turn.completed`、`turn.failed`/`error` 与进程退出状态，区分“完整成功/带部分文本的失败/可用部分结果”，不得把失败或截断标成 `stop`；`Chat` 合并非零退出、ctx 取消与解析结果判断。测试超 64 KiB 行不静默丢后续行、末尾截断 JSONL、failed/error 后有文本、非零退出有 stdout、正常完整流不回归。 |
| **AUTH-04｜登录限流与入口识别不一致** | 成立。`web/backend/api/auth.go:155-159` 登录限流按 `auth_login_limiter.go:53-58` 的 `RemoteAddr`；`:32-50` 只裁剪当前 IP 时间片，从不回收 map 中其他地址/空条目；`web/backend/middleware/access_control.go:36-53` 在可信代理下解析 `X-Forwarded-For`。反代后所有用户共享代理桶，直连来源持续累积 map。 | 抽取共享“可信代理下客户端身份解析”供入口过滤与登录限流使用，非可信来源忽略转发头（XFF 等）；限流状态设总条目上限并全局清理过期桶（写时扫描或定时），访问加锁；可选按来源+账号组合限流，错误 fail closed。测试可信代理后不同 XFF 用户桶独立、非可信来源伪造 XFF 不影响桶身份、过期桶被回收且状态有界、达到阈值返回 429。 |

---

## 整改实施完成记录（2026-12-15）

66 项（P1 22 + P2 36 + P3 8）已按上述复审方案完成实现与测试，按子系统分批本地提交，未推送、未打 tag、未触发 Release、未操作服务器。主库 Schema 仍为 v4、配置 Schema 仍为 v3；未恢复 SILK 出站，未删除任何已发布配置字段。

### 分批提交

| 批次 | 提交 | 范围 |
| --- | --- | --- |
| 1 | `44755e3f` | MEM-01..09：遗忘清理租约 fencing、备份配对证明、严格账本比较、灾难还原与整机回滚/归档预算、跨进程资源锁 |
| 2 | `e1a919ac` | MSG-01..04、CH-01..08：出站终态、忙队列持久化、媒体分片、WeComApp/MaixCam/MQTT/Email/LINE/别名渠道与设备静默通知 |
| 3 | `0ca6ce3f` | AUTH-01..04、PRO-01..05：Dashboard setup token/会话吊销/默认回环/统一限流、更新器签名与目标白名单、主动投递代次/心跳私有边界/重试/原子启停/Evolution 授权 |
| 4 | `fd105b5f` | MOD-01..05、MED-01..07：流式终态截断、跨源重定向、父超时冷却、MCP 关闭竞态、Codex CLI 终态；图片像素前置限制、ASR 约束、真正 MP3 校验、MediaStore 竞态、TTS 下载守卫、仅清理 MP3、错误脱敏；配置写锁与双文件原子发布底层 |
| 5 | `df0d20dc` | CFG-01..06、TOOL-01..03、CLI-01：配置维度/草稿/温度/锁与重载代次/候选切换、Cron 单次提交、ZIP 预算与原子发布、文件 no-replace 原子写、onboard 不覆盖 |
| 6 | `f4d2814f` | UI-01..05、I18N-01、REL-01..06、DOC-01..02：修复预览 guard、Instructions revision、聊天切换代次、Cron 调度保留、历史分页；五语言补全与校验脚本；发布工作流参数隔离/草稿校验/TOS/Docker/MaixCam 安装器/站点断链；Echo 与 Cron 中文参考 |
| 6.1 | `4ef4833f`、`1f38063f` | UI-04 补强：Dashboard 编辑保留 `tz`，Cron `next_run` 使用调度时区计算；UI-05 补强：过期分页请求清理加载状态 |
| 7 | 文档同步提交 | 仓库 `docs/**`、`CHANGELOG.md`、根 `README.md`/`AGENTS.md`、站点中英镜像与本记录 |

### 验证记录

- Go：`go build -tags 'stdjson,goolm' ./...` 通过；受影响包全量测试通过，包括 `./pkg/agent ./pkg/memstore ./pkg/gateway ./pkg/media ./pkg/audio/... ./pkg/mcp ./pkg/providers/... ./pkg/config ./pkg/cron ./pkg/tools/... ./pkg/utils ./pkg/skills ./pkg/instructions ./pkg/statebackup ./pkg/resourcelock ./web/backend/... ./cmd/...`；另运行 `pkg/providers/bedrock` 带 `bedrock` tag 测试与 `pkg/mcp` `-race` 测试通过。
- 前端：`pnpm run lint` 0 error（保留 8 条既有 warning）、`pnpm run build`、`pnpm run check:i18n`（五语言 1382 键一致）通过。
- 文档：`make lint-docs`、`cd site && npm run build`（断链设为 throw）、`git --no-pager diff --check` 在文档提交中验证。

### 实施边界与运维前提

- 更新器默认 `officialReleasePublicKey` 为空，未注入受信 minisign 公钥前自更新按 fail-closed 拒绝；正式发布需在构建 ldflags 注入公钥，并在 Release 资产提供对应 `.minisig` 文件并完成签名密钥管理。
- 发布工作流已改为默认创建草稿、校验制品后再按输入发布，但本次未执行任何发布动作；`workflow_dispatch` 参数与外部 TOS/Docker/MaixCam 真实环境仍需在受保护环境完成发布演练。
- 渠道真实租户/平台验收（飞书、钉钉、WhatsApp、Email 认证头、MQTT Broker、WeComApp 回调、MaixCam 设备、Discord 语音）与真实第三方 Provider/CLI 集成仍依赖部署环境，代码测试以桩/协议/fixture 覆盖。
- 图片未知格式（无 DecodeConfig 解码器的 WebP/BMP 等）按 fail-closed 拒绝；ASR 分段/并发/超时与图片像素预算当前为包内常量；TTS 私网白名单通过 `config.json` 字段配置，未扩展 Dashboard 表单。
