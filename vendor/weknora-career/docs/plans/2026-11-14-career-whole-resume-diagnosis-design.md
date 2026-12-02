# 整份简历模型诊断设计与落地计划

日期：2026-11-14。状态：依据项目所有者已批准的十项完整交付设计补充具体方案，供主 agent 审定和整合；本文件不是已实现、已迁移或已验收的声明。初稿阶段仅新增本设计文件；后续实施契约与实际检查范围见下述具体化及 API v0.12，不能把设计或代码当成完整产品验收。旧供应商密钥尚未撤销，真实 DeepSeek/百炼调用继续关闭。

基线：`main` 已整合至 `6657e44`；当前隔离分支沿用该产品实现。范围对应 [PRD](../career/PRD.md) 模块 2、`/career/resume-analysis`，继承 [完整设计](2026-11-04-career-completion-design.md) 与 [完整计划 C 项](2026-11-04-career-completion-plan.md)。不重做既有上传、解析、结构审阅或原文定位，不新增应用数据库。

## 实施时的具体化（不代表完整验收通过）

主 agent 审定选择完整人工审阅方案：明确选中 saved review 后，除原文外再对其全部 claims/diagnostics 的无损规范 JSON 建立独立 manifest，原件与人工陈述引用类型分开；不只发送相交条目或把 review pin 误称完整审阅。原文和规范审阅各最大 1 MiB，分别最多 272 个 leaf，因此保守硬上界为 544 leaf/1087 个调用，仍逐次明确授权，并非默认费用。

下文最初单来源的 272/543 和 16 MiB 容量数字由双来源实施契约细化：owner 正文上限为 64 MiB，以容纳最大双来源 leaf、分层汇总输入/结果和决定历史，而非因自身单来源配额排除已接受材料。完整实际 messages 仍必须满足选中 profile，供应商窗口未知不假定可用；最终数字、最大样本和验证结果以 `API_CONTRACT_V0_12.md` 及相应实际检查记录为准。旧密钥禁用和真实质量待验收不变。

## 1. 代码事实与本次目标

| 已有实现 | 可直接复用的边界 | 仍缺的能力 |
|---|---|---|
| `CareerStructureRepository.Basis` | 当前本人/成员关系、不可变 document/version/run、文件与文本独立哈希、parser、完整提取文本和原生 blocks；原文最大 1 MiB UTF-8 | 不能把结构候选前 200 项当作整份材料 |
| `CareerStructureReview` 与 138 迁移 | 人工修改/确认、来源重建、CAS、不可变修订历史、源删除级联 | 人工确认不是模型诊断，也不等于事实核验 |
| `career_resume_diagnosis.go`、`careerstructure/diagnosis.go`、API v0.11 | `mode=local_rules` 的只读整份文本扫描、三类章节状态、逐字定位、显式前 100 项显示限制 | 没有模型调用、持久诊断报告、报告历史或逐项诊断决定 |
| `careermodelsnapshot`、原生私有 Chat、预算/凭据准入、队列/发送监视器 | 冻结目的地与模型协议、完整消息披露、一次性调用、持久预算、撤权与迟到阻断模式 | 新诊断须单独接入，不能借另一操作获得发送权限 |

目标是完整的“选择私有简历版本和成功解析 → 可选已保存人工审阅 → 规划全文检查 → 明确披露与授权每次调用 → 分段检查及跨段汇总 → 原文核对 → 逐项个人决定 → 历史/刷新/删除”使用链。诊断讨论缺失、模糊和证据不足，不产生录用概率，不替用户编造经历、结果或能力。

## 2. 方案选择

采用独立的 diagnosis 操作、持久分段计划和有覆盖证明的汇总图。短简历可直接用一次同时承担全文检查与汇总的调用；长材料自动按同一协议扩展为分段和分层汇总，所有实际调用分别授权和计入预算。

单次发送整个原文实现最少，但无法覆盖现有 1 MiB 文本上界及较小模型窗口；不能用静默截断解决。复用 rewrite 的 operation 也不合适：它强制依赖 composition、JD、已确认边界和 1–20 个改写目标，170 的操作约束只有旧排序/`rewrite`。私有 Agent 的固定检索候选只能证明选中证据范围，不能代替遍历全文。保留这些现有流程，不扩大它们的授权含义。

## 3. 来源与覆盖清单

服务端从 Basis 重建正文，客户端只提供规范来源 ID、成功 extraction run、可选已保存 structure/revision、模型 ID 和幂等键。未保存草稿不进入模型；是否包含已保存人工审阅必须在界面和消息中明确选择。原件逐字内容、人工陈述及已确认决定分别标识，人工文字不能重新标成原件引文。

报告冻结 `document_id/version_id/extraction_run_id`、source/text SHA-256、parser、可选审阅修订、计划/提示/输出 schema 版本、模型快照及 context profile 摘要。允许明确选择历史不可变版本；新版本或新审阅不悄悄替换原报告的输入。来源删除、身份/成员失效始终阻断读取、发送和发布。

全文按 Unicode rune 范围 `[0, text_runes)` 规划，不从 claims 或检索 TopK 反推覆盖。每个 leaf 包含不重叠 `core_range`、可选前后 `context_ranges`、正文与原生 blocks 的摘要。只在完整 Unicode 边界切分，优先段落/原生块边界；超大单段仍须在 rune 边界继续拆分。重叠上下文用于理解，不能重复计入完成范围。

服务端必须证明 core ranges 从 0 连续到 text_runes，空洞、重复、越界均不成立；所有 core 原文拼接及哈希必须等于冻结全文。源文超过 200 个结构条目、无候选集或有未分类内容都不能丢失。coverage manifest 单独版本化并参与请求/结果摘要，变更分段产生新计划修订，不能沿用旧确认 nonce。

“覆盖全文”表示所有提取文本范围进入了合约内检查，**不表示模型发现了所有问题、资历已核实或原文件图片/OCR 已完整恢复**。原生位置的 full/partial/unknown 与模型输入覆盖分开呈现。扫描/OCR-needed、加密或损坏导致解析失败时不得生成成功诊断；已有明确拒绝流程保留，完整浏览器矩阵仍要实测。

## 4. 模型窗口与长材料

从同一个冻结 `careermodelsnapshot` 读取有效 ContextWindow/MaxOutputTokens；必要时仅增加返回不可变整数的窄访问器，不再查询可变 catalog。不得对诊断沿用“窗口未知即假定很大”的聊天兜底。现有 `internal/agent/token/estimator.go` 可作估算，但其 cl100k 计数对其他模型不是精确 token 数，更不能作为真实账单。

对实际将发送的完整 messages 计量，包含 system、schema、来源标识、重叠上下文和派生输入；使用受信任部署 profile 的保守余量、消息字节上限、输出保留额及原生协议校验。输入长度、允许模型、上限和提示版本均纳入披露与摘要，客户端不能扩大。

| 维度 | 初始实现的明确边界 |
|---|---|
| 来源 | 复用当前最大 1 MiB UTF-8 提取文本；不降低为前 200 claims 或首段 |
| leaf 核心范围 | 默认不超过 16 KiB UTF-8；模型窗口较小时可降至 4 KiB，末片允许更小；context 额外受完整消息预算约束 |
| 计划规模 | 最多 272 leaf；汇总最小 fan-in 2，最多 271 个汇总节点；总模型调用硬上限 543，默认短简历通常 1–3 次，不等于自动授权 543 次 |
| 单节点结果 | 有独立字节/条目上限，建议最多 8 KiB 的模型结果；超限或供应商截断不是成功，不截掉尾部 JSON/结论以换通过 |
| 整体报告 | 包含全部节点结果、引用及个人决定；按 owner 锁计算实际存储容量，初始独立上限 16 MiB，分页读取，不套用规则检查前 100 项的显示截断 |
| 生命周期 | 报告计划最多 7 天；每次待发送意向最多 5 分钟。跨日继续仍使用真实当日预算，不重置旧 reservation |

除末片外，优先原生块/段落边界只能在核心字节预算末尾 5% 内选择；没有合适边界则按 rune 硬切，不能因许多短段落耗尽 leaf 数。4 KiB 预算还要考虑 UTF-8 边界最多 3 bytes 的损耗，因此不能简单把 1 MiB / 4 KiB 写成保证恰好 256 片；272 的初始上限留出这一确定性边界余量。实现须给出实际计划的数学上界并用混合 1–4 byte 字符、换行和最大源文验证。

这些数值是待实现的容量契约，须由最大源文、最小受支持 profile、最坏转义和输出样本实测后固化。至少一个允许的模型 profile 必须证明能在现有来源上界内规划完整覆盖；不能把“超长一律不支持”当作本目标的交付。

若选择的模型连最小片段、固定提示及输出保留额都放不下，规划在发送前明确为 `model_context_unfit`，要求选择合适 profile，仍可用规则检查。若供应商实际拒绝窗口，保留已消费调用事实，当前步骤失败；只可在用户查看新完整消息后，以更小片段建立新计划/新尝试。不自动重试、换模型或删掉剩余片段。无法在上限内得到完整计划时不出现“全文完成”；已有有效结果只可作为 partial 阅读。

## 5. 分层汇总与完成判定

leaf 输出只描述其 core 范围，context 可引用但不成为另一份覆盖。输出包含已检查范围、问题或明确“当前片段未识别到问题”、材料不足/结果不完整状态、可定位引用及供跨段核对的有来源事实描述。不让模型返回 owner、来源版本、确认状态或伪造总覆盖率。

较长材料以实际节点结果构建平衡汇总图。每个节点只接收固定的全部 child IDs、child 摘要/问题描述、规范引用及覆盖摘要；完整消息装不下时分组增加层级，不用 TopK 或任意丢弃 child。父子边和每一批输入摘要持久保存，至少合并两个 child 才能减少未汇总集合，避免无限单 child 压缩循环。

所有 leaf finding 独立保存和分页展示。最终短摘要可以突出部分问题，但不能删除其他 finding；本地去重保留全部成员 ID/来源，不能把没有进入摘要的问题当不存在。跨段结论只能引用同一冻结来源中已提供的准确证据 ID；需要额外原文才能判断时标为待核对，不伪造引用或暗中再调工具/模型。汇总生成的文档级缺失提示也只是对本次材料的判断。

只有如下条件同时满足，报告才可为 `complete`：manifest 全文无缺口；每个必需 leaf 成功并通过输出/来源验证；全部必需汇总边闭合并得到最终根结果；没有遗漏/溢出/unknown 节点；最终发布事务再次通过当前身份、来源、期限及取消检查。一次 provider finish_reason=stop 不等于整份完成。

若任何 leaf/汇总缺失、失败、预算不足、未知投递或未授权，报告不可 complete；展示已完成范围、缺口和原因。用户主动停止的报告为 cancelled，已有有效结果仍有其范围标记。不能用“其余片段没有问题”填空。

## 6. 每次调用的披露、同意和预算

计划预览首先展示全文范围、预计 leaf/汇总数量、调用数量上界、选定模型/目的地、保守 token 估计及预算剩余。数量是上界而不是费用承诺；只有有可信版本化价格配置时才可展示估算金额，真实费用以供应商返回/账单证据为准。

最小使用链一次授权一个已就绪步骤：服务端重建完整 system/user messages 与 exact_payload → 用户查看全文并勾选初始未选的确认框 → 创建稳定 idempotency key → 确认仅排队该步骤。已知 leaf 消息可以逐条预览；后续若增加批量 UX，也必须为每个已冻结消息分别明确选择并保存独立授权，不能用“允许完成剩余全文”授权未来未知正文。

汇总消息依赖实际 child 结果，必须等输入确定后再展示和取得新的明确同意。第一次“开始诊断”不能预授权尚未生成的汇总请求；报告读取、个人决定和刷新不会发送。

每一个真实模型请求对应独立 call UUID。调用 `careerAdmitModelRequest(tx, scope, "diagnosis", callID, modelID, false)`，reservation 的 run_id 指向 call，而不是整个 report，否则长材料会被少计。重用每日预算、个人凭据 revision 和 request immutability；叶子与汇总均计数。reservation 表示一次可能发送的准入事实，不冒充供应商实际收费。

ConsumeSend 在同一个 owner 锁事务内确认来源、成员、report/call 状态、nonce、完整 payload/protocol/model/credential digest、当前个人发送许可、预算与部署开关，再写 reservation 和 send_consumed_at。之后才创建原生一次性 permit。使用 `careermodelsnapshot` 的冻结原生私有 Chat、`WithPrivateModelCall`、无缓存保留/日志正文、无隐藏重试或工具调用。不继承共享 KB/Agent 的普通权限或其他操作许可。

`watchCareerSend` 复用有界检查框架，但 diagnosis 必须提供自己的完整 Check fence；发送前同步检查一次，不能等首个 ticker。关闭许可、轮换凭据、源删除、取消和 deadline 都阻断新发送/迟到发布。取消不声称供应商未收到、不承诺撤回或退款。

## 7. 持久状态和队列恢复

| 对象 | 状态与不变量 |
|---|---|
| report | draft / awaiting_consent / queued / running / complete / partial / failed / cancelled / expired；另有未知调用计数和 delivery_may_have_occurred，不能用 failed 掩盖 unknown |
| call | pending → awaiting_consent → queued → leased → sending → succeeded / failed / unknown；unsent 可 cancelled/expired/skipped；sending 不得回到 queued/pending |
| intent | 冻结单一 call 消息摘要，过期/消费不可重新使用；同确认键只返回同一 call，不换正文或再次扣准入额度 |
| finding decision | pending / accepted / dismissed；追加带 expected_review_revision 的个人决定快照，不修改模型结果或原事实 |

Redis 任务只携带一个规范 call UUID；worker 从 PostgreSQL 重建 owner、来源、完整输入和授权。新任务类型 `career:private_resume_diagnosis`，复用 TaskEnqueuer、QueueDefault、SyncTaskExecutor 和 ResourceCleaner 的生命周期。MaxRetry(0)，Redis 重复投递只触发幂等状态核对；不能把 Redis “有任务”作为发送许可。

队列写入失败保留 PostgreSQL 的 unsent 状态，可在确认有效期内显式重新入队；恢复扫描仅处理尚未 ConsumeSend 的有效已授权 call。消费后进程丢失、网络超时/断连或无法确认最终响应，一律 unknown，保留 reservation、nonce 和可能投递事实。即使确认消费后尚未真正建立连接，也不能猜测安全而自动重发。用户只能在明确旧尝试可能收费的提示下发起新意向。

可确认供应商已完成但 JSON/引用不合约时记 failed/invalid_output，不自动做付费 JSON 修复。迟到回调、重复完成及 stale lease 不覆盖已有终态。重启可以重建计划进度与已完成结果，不能借重启清零预算、TTL 或 unknown。

通用 task inspector 对 `career:` 的现有隐藏规则继续生效；同时把新类型接入 payload/trace/dead-letter/panic/logging 的实际保护，不只改类型列表。不得在通用任务详情暴露 call/report ID、来源或消息，不提供绕过专属取消流程的通用 retry/delete。

## 8. 诊断内容、个人决定与历史

finding 至少包含稳定 ID、category（结构/清晰度/证据/跨段一致性）、基于材料的描述、建议/待确认问题、scope/core range、规范 evidence IDs 及 `semantic_support:not_verified`。来源有直接文字时引用必须由服务端按绝对 rune 范围重建、计算 quote hash、映射真实 locator；模型给出的 quote、页码或 bbox 不是权威。

document-level 缺失项绑定整份来源和已检查范围，evidence 可以为空，措辞必须是“本次提取材料中未识别到…”，不能推成“原文件一定缺少”或“此人没有相关能力”。标记为 model/inferred，不评学校、联系方式或受保护属性，也不生成能力/录用概率。

接受/忽略/保留待确认只记录用户对建议的决定，不能升级来源事实、原结构 claim、改写批准版本、记忆或匹配分。需要修改本人陈述时回到已有结构审阅，保存新修订；旧报告继续按旧 pin 展示，不自动用新事实重算。新诊断须明确选择新 pin 并重新披露。

报告结果、消息/输入清单、节点输出与每次决定修订均不可变；页面可恢复 report ID、读取进度/历史和定位，不能用 localStorage 中的正文当恢复权威。切来源、账号、run、hash、审阅修订时清除旧报告/定位及未确认的发送框，401/403/404 清除私有缓存。请求单飞，保留未保存结构草稿，不自动接受页面重载放弃草稿的确认。

## 9. 现有 PostgreSQL 的 173 迁移

173 为建议的下一个未占用版本，实施前重新核对，单一 agent 独占。停止同库旧 API/worker 后升级，使用现有应用库；不通过手工补表或新业务库跳过正式迁移。

最小表族为 `career_diagnosis_reports`、`career_diagnosis_calls`、`career_diagnosis_intents`、`career_diagnosis_review_snapshots`、`career_diagnosis_receipts`。plan/coverage、节点结果和规范 finding 可放受字节/shape 约束的 JSONB，不先新增通用工作流数据库或拆出一表一个 finding。每行 tenant+subject；report 通过完整复合 FK 绑定 document/version/extraction 输出与可选保存审阅，call/intent/review 再通过复合 FK 绑定本人 report/call。

迁移必须完成：

- 在 172 最新 `career_model_request_reservations_operation_check` 的九个已有目的之后增加 `diagnosis`，不删掉 embedding/answer/agent/投影/召回/评测；诊断不冒用 `composition`。
- 为 calls 安装 `career_preferences_send_guard('diagnosis','send_consumed_at')`，并扩展实际 guard 安装入口。已有 reservation/credential guard 保留；增加 call 身份、消息/计划/model digest、一次消费、有效 lease/deadline、合法状态转移和不回退 send marker 的数据库保护。reservation.run_id=call.id、model_id 与该 call 一致。
- plan/basis/结果 immutable；报告完成须由数据库可复核的 required-node/coverage 摘要及现存成功节点支撑，不能只靠客户端 complete=true。决定追加 CAS revision，不更新历史快照。
- 源文件/版本/解析输出删除级联清理报告、消息派生、节点和个人决定；前台删除影响预览纳入报告/节点集摘要、取消/unknown/可能投递数量与正文容量。opaque 请求 tombstone 和 reservation 的保留语义不削弱，损坏/未来 JSON 不能阻止依法删除正文。
- REVOKE PUBLIC，owner/活动成员和 source 锁复用当前 repository 实践；同租户管理员和 API key 不获得隐式访问。
- down 在任何 diagnosis 报告、意向/结果/决定、收据或 reservation 历史存在时拒绝，不能删发送事实或 source 以伪造可回滚。空库 down/up 和失败原子回滚必须实测。

恢复工具同时更新到 173：全表/序列/视图指纹自动包含新对象，但 `MAX_MIGRATION`、`quiet_sql`、审计版本和测试必须明确增加 diagnosis 的 queued/leased/sending、有效未消费意向和仍可执行的租约。仅存 partial/unknown 终态历史不等于需要重发；恢复启动的模型开关仍关闭，不能把导入 Redis 队列当新授权。

## 10. 最小 API 与页面链

路径均在现有 `/api/v1/career`，沿用严格 JSON、Web owner、no-store、统一安全错误；v0.11 的 rules diagnosis API 行为不变。新增契约另立版本，不复用旧 DTO 的 `mode=local_rules`。

| 建议接口 | 最小语义 |
|---|---|
| GET `/diagnosis-capabilities` | 默认关闭、允许模型与实际受支持 context profile；未配置如实显示 |
| POST `/resumes/:id/versions/:version_id/model-diagnoses` | 基于成功 run/可选审阅 pin 建立或幂等返回完整计划；无外发 |
| GET 同来源 `/model-diagnoses`，GET `/model-diagnoses/:id` | 分页历史、coverage/状态/节点摘要；不自动执行下一步 |
| POST `/model-diagnoses/:id/calls/:call_id/intents` | 对单一就绪节点冻结并返回完整待发消息；不外发 |
| GET `/diagnosis-intents/:id`，POST 同路径 `/confirm` | 重读披露；approved=true+稳定幂等键确认一次；仅排队该 call |
| POST `/model-diagnoses/:id/cancel` | 取消报告后续执行及结果发布，保留可能投递事实 |
| GET `/model-diagnoses/:id/findings` | 按冻结结果分页，不截断后伪称无其他问题 |
| GET/PUT `/model-diagnoses/:id/review`，GET `/review/revisions` | expected_review_revision 的个人决定 CAS、只读历史；不接受替代模型正文 |

页面在现有原文/结构审阅处并列“规则检查”和“模型诊断”，无保存候选集仍可诊断；未保存草稿时明确只用原文。流程展示 plan → 当前步骤完整消息/确认 → 排队/在途 → 实际部分/完整结果 → 引用高亮/逐项决定 → 历史。新报告标题明确“模型建议，未经事实核验”；真实配置未就绪时禁用发送，不用合成成功替代。

## 11. 可实施文件范围与纵向切片

| 层 | 预计新增/改动文件 |
|---|---|
| 领域及证据 | `internal/infrastructure/careerstructure/diagnosis_plan.go`、`model_diagnosis.go` 及同包必要测试；复用现有 prepare/evidence，避免复制第二套 locator/quote 校验 |
| 原生模型 | `internal/application/careerdiagnosismodel/model.go`、`prompt.go` 及协议测试；复用 snapshot/private Chat/strict JSON；snapshot 仅增加必要的只读 context limits 访问器 |
| DTO/持久边界 | `internal/types/career_diagnosis.go`、`career_diagnosis_storage.go`、`interfaces/career_diagnosis.go`；173 up/down |
| 仓储 | `internal/application/repository/career_diagnosis.go`、`career_diagnosis_work.go`、`career_diagnosis_review.go`；已有 preferences/credentials/send guard 和删除影响接线 |
| 编排/任务 | `internal/application/service/career_diagnosis.go`、`career_diagnosis_worker.go`、`career_diagnosis_task.go`；复用 watchCareerSend/TaskEnqueuer/ResourceCleaner |
| 应用入口 | `internal/config/career_diagnosis.go`、`internal/container/career_diagnosis.go`、`internal/handler/career_diagnosis.go`、`internal/router/routes_career_diagnosis.go`；现有 config/container/router/async/sync task 注册及私有观察保护 |
| 前端 | `CareerResumeModelDiagnosis.vue`、`resumeModelDiagnosis.ts` 与已有 `CareerStructureReview.vue`/API/types 的窄接线；复用来源和高亮组件，不替换结构审阅 |
| 交付边界 | 新 API 契约、ACCEPTANCE_STATUS、verify_career/CI、新 173 backup/recover quiet/deletion 测试；不顺手重构其他模块 |

按以下顺序实现和验证，但不能把任意中间阶段称为整份模型诊断已交付：

1. 固化契约和纯领域计划器：完整原文、Unicode/blocks、超过 200 claims、1 MiB、多分片、DAG、窗口不足/溢出、引用及不确定性；所有供应商保持关闭。
2. 173 与 repository：同一现有测试库的 owner/source/current membership、intent/nonce、call 级预算、claim/consume/complete、结果/决定历史、删除/回滚保护，完成真实 PG 测试。
3. 接入原生 adapter 和 queue：先以受控 transport 覆盖至少一次单片和一次多片+汇总的完整真实序列化调用，不用生成空白 mock 报告冒充成功。Redis 重投、进程丢失及取消在新 PG 状态下实测。
4. 同一最小 vertical slice 同时打通真实 JWT API 和既有 `/career/resume-analysis` 页面：不先长期交付一套没有 UI 的“安全基础”。完成完整消息确认、实际调用、引用、决定保存、刷新及历史。
5. 用超过一模型窗口且超过 200 条来源条目的材料执行全部 leaf 与汇总，故意失败/不确认一个尾部片段证明不能 complete；再完整完成并核对 coverage、预算和 source 不变。最大 1 MiB 可先用受控 transport 实测机械全覆盖，不能将其当真实语义质量。
6. 增加真实 Redis/worker/API 重启、断连 unknown、晚到取消、source/成员/凭据撤权、删除及恢复检查；将新发送族加入最新 Docker/迁移/备份协议。
7. 旧密钥已撤销、新密钥通过安全设置保存且费用上限明确后，才做真实供应商代表性短/长简历、人工相关性/引用支持性及失败报告。最后才更新 catalog 和验收台账的完成状态。

## 12. 必须留下的直接证据

| 验收要求 | 能证明它的最小证据 |
|---|---|
| 全文而非候选子集 | 0 到 text_runes 的 core manifest、原文拼接哈希、超过 200 claims 和最大源文的执行 ledger；尾片未完成时 complete 被拒绝 |
| 无静默截断 | 上下文最小边界、超大单段、最坏 JSON 转义、provider context 拒绝、输出容量/finish_reason 非完整与丢 child 的负例 |
| 引用可信及缺失不确定 | Unicode/emoji/组合字、跨 PDF 页/DOCX 块、多段引用、造假 quote/hash/locator/旧 run/伪造缺失“证据”均拒绝；用户可在页面定位 |
| 每次实际调用独立授权/预算 | 实际记录的全部 wire messages 与已确认 digest 一致；leaf/汇总各扣一个 reservation；刷新/历史/重复确认不再发送；容量争抢真实 PG race |
| 无未知重发 | 在 ConsumeSend 前后、发送前后、收件后断连、完成前崩溃逐点注入；重启后可能投递者 unknown、reservation 保留、无第二次请求 |
| 用户决定与历史 | 接受/忽略/待确认 CAS；旧结果/旧决定修订不变；新原件/审阅不悄悄替换旧 pin；原 claims/原件/匹配分不变 |
| 隔离与删除 | 同/跨租户、管理员、机器 key、在途失权/删除；无来源时报告/正文/引用拒绝且缓存清空；损坏 JSON 仍可删除派生正文 |
| 持久化与恢复 | 真实 Redis、worker/API PID 重启、队列缺失及重复投递、173 空 rollback/非空拒绝、源冻结备份/恢复后默认无外发 |
| 真实产品与质量 | 真实登录浏览器上传→解析→人工修正→模型诊断→定位→决定→刷新/历史，桌面/手机/键盘及错误矩阵；轮换新密钥后的真实输出和人工支持性标注，不以引用字面合法替代语义正确 |

所有结果分别标注受控/真实服务/浏览器/供应商/人工质量的证据层级。当前文档不勾选完整目标第 2 项，也不承诺任何尚未运行测试已通过。
