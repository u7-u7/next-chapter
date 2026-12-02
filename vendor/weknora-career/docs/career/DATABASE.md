> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# 数据模型与隔离设计

状态：本页保留 D1 设计背景，但当前已经存在 000135–000155 的 PostgreSQL Career 迁移及分范围合成验证。**下面第3节旧实体表不是现有物理表清单**，不能照它建表或推断 AI/索引已实现。精确 schema 以 `migrations/versioned` 为准，验收以 COMPOSITION_STATUS（参见公开验证说明） exact SHA 为准；SQLite/Lite、干净部署与全产品验收未据此成立。

## 当前实际迁移导航（2026-10-30）

| 迁移 | 实际职责与边界 |
|---|---|
| 135 | profile/goals 基础 |
| 136–137 | 私有文件/手工 JD 不可变版本、提取任务/结果/请求收据 |
| 138–139 | 人工证据结构与覆盖匹配；不是自动诊断/录用概率 |
| 140–144 | 编排/完整人工 block 边界、生成运行/意向、审阅与批准版本 |
| 145 | 私有投递列表/Kanban 数据及事件 |
| 146、148 | 私有面试会话与独立生成 ledger；持久化不自动启模型 |
| 147 | 编排跨 boundary 单次发送 slot/未知结果恢复门禁 |
| 149–150 | 原生私有 binding/policy/chunks 基础；不证明搜索扩展或完整 RAG 已开放 |
| 151 | 人工30天计划、版本、任务与自报打卡，按用户时区民用日期；不是 AI 路线/技能掌握 |
| 152 | 私有 candidate/confirmed 记忆及固定来源、历史、删除收据；未索引，发送风险由155实际关联/消费记录区分 |
| 153 | 人工评测数据集/证据/观测与收据；不是实时 provider 运行 |
| 154 | 文件 JD 与提取 document_kind/来源约束；保留旧 resume 请求指纹与 manual JD |
| 155 | 记忆→面试精确来源/历史依赖、不可变最终披露、删除影响预览/收据、不可逆上下文擦除骨架；不自动启用模型 |

迁移应由项目真实迁移工具按依赖顺序执行，不能只执行表中单号或跳过上游基础表。测试为了隔离会显式构建完整所需依赖，不等同生产安装。尤其154依赖已有 documents/versions/runs/structure_sets/native_bindings（136/137/138/149）；DOWN 与预检在同事务固定顺序锁表，仍有文件 JD 时拒绝回退，不转换/删除数据。UP/DOWN 非滚动：停止旧 API/worker 后评估，不能旧 binary 与新 schema 混用或自动删 opaque receipts。

现行细则：[解析](DATABASE_V0_3.md)、[面试](INTERVIEW_GENERATION_STORAGE.md)、[路线](ROADMAP_PROGRESS_CONTRACT_V1.md)、[记忆](MEMORY_PRIVATE_CONTRACT_V1.md)、[评测](EVALUATION_CONTRACT_V1.md)。来源历史 union 与删除级联按各表外键/trigger；编辑或移除当前 ref 不等于解除历史依赖。记忆 `db_absence_verified` 仅证明受检 DB 私文表无行，`not_indexed` 不是“已清除远程索引”。


## 155：记忆派生、显式级联与不可逆骨架

精确字段/限制以 [MEMORY_CONTEXT_CONTRACT_V1](MEMORY_CONTEXT_CONTRACT_V1.md)、
MEMORY_CONTEXT_STORAGE_LEDGER（参见公开验证说明） 和实际155迁移
为准。下述是当前机制导航，不是迁移、升级、浏览器或真实模型全部验收声明。

- 选择只提供memory ID和期望revision；服务端在同owner授权事务重建当前confirmed
  正文、来源与历史标签。选中或历史非空即V1；空selection不能省略已发布历史。
  完整Issue披露不可变，含最终system/user消息而非仅hash；真正删任一关联源会清
  整份私有披露，不仅删某一标签。读历史/原成功键是只读恢复，不重新Prepare/send。
- 待发送引用与真正发布的session lineage分开。只有实际发布输出的同事务才建立
  会话派生边；未消费/未知运行不能自动扩大为整段既有会话删除。发布、删除、
  再次校验在规范owner锁下串行，历史union参与拒环及反向删除，不靠当前ref逃逸。
- 六类根resume/job/match/roadmap/memory/interview（memory另含reject）都须覆盖
  删除门禁。预览列完整影响含composition/evaluation等叶对象，但叶对象不是新增
  反向记忆循环边。Apply在owner锁内复算图、CAS、会员epoch及发送风险，再验证
  声明的私有行不存在；旧路由有新增已发布依赖时先409，不先删后弹窗。
- `context_erased_at` 是单向不可逆状态。完整上下文/来源/披露私文被删除，ledger
  保留opaque ID、必要FK、slot head/epoch/attempt、发送消费风险及原key关系。
  未发送变cancelled，可能已发送变unknown；不能重排queued、重置head或填回私文。
  零64hex只允许擦除骨架，绝不是发送资格；读取/worker先检查擦除标记再比digest。
- safe generation-history用run/tombstone区分；墓碑不是删空字段后的普通run DTO，
  不包含被擦模型/源正文。旧成功恢复和未知风险不能变成新发送许可。
- Memory Get将关联`explicit_interview_context`与消费证据
  `delivery_may_have_occurred`分开。旧memory删除/拒绝结果保守为
  `not_recalled` / `not_verified`，即使原key恢复也不推断从未外发；索引仍not_indexed。

边界：图256根/1024边/深度16；披露1MiB、owner累计100MiB；预览20个active、
1000条保留/20MiB、最多4096影响项。删除收据10000上限会阻止**新Apply**，整体
拒绝而非部分删；成功same-key receipt先于新配额/expiry检查。独立管理员超限
隐私擦除流程仍为产品缺口；不得删除收据或清计数“解锁”而破坏防重放语义。

155非滚动升级必须停旧API/worker。DOWN预检与DDL同一锁定事务，存在任何155
对象（包括无link但仍有V1 ledger、擦除骨架、预览或receipt）即fail closed，不能
自动擦除/改协议以通过回退。新子系统限定PostgreSQL；缺155 schema不是授权放行
或静默fallback。管理员直接SQL/租户销毁不在本交互同意API内，须另行审计，不
伪称FK/trigger本身取得了用户级联同意。DB无行不证明WAL、备份、缓存或远端已擦。


## 1. 统一约束

- 个人记录拥有 `tenant_id BIGINT NOT NULL`、`subject_id VARCHAR(512) NOT NULL`（服务端 principal StorageID）；任何子记录、任务、索引和缓存不得只用 UUID 查询。
- `id VARCHAR(36)` UUID；`created_at/updated_at TIMESTAMPTZ NOT NULL`；可修改记录 `revision BIGINT NOT NULL DEFAULT 1 CHECK(revision > 0)`。
- UUID不可猜不是访问控制。即使租户管理员，也不能跨subject读私人职业资料。`subject_id` 不是前端提交字段。
- 原始文件、简历版本、JD版本、评估数据集版本不可变。版本更新以新行保存，不覆盖证据。
- 子对象引用使用含 scope 的组合外键，或由同事务 scoped lookup 保证；只有 UUID 的外键不足以防跨scope链接。
- 不默认启用数据库RLS后宣称完整隔离：Go service/repository必须显式scope。若以后用RLS，应测试连接池事务上下文清理和后台worker。
- 搜索列表索引先scope，再过滤/时间；文本/JSONB不能放入未经审查的全局日志或analytics。

## 2. D1真实持久化表

### career_profiles

| 字段 | 类型/约束 | 含义 |
|---|---|---|
| id | UUID PK | 服务端生成；JSON字符串 |
| tenant_id, subject_id | 组合 UNIQUE、NOT NULL | 一个scope一份当前档案 |
| display_name | varchar(80), non-null default '' | 用户自报称呼 |
| education_level | varchar(40), non-null default '' | 用户自报，不自动背书 |
| graduation_year | integer nullable, 1950–2100 | 不要求用户填写 |
| city | varchar(80), non-null default '' | 当前城市 |
| experience_summary | text, non-null default '' | 4000字符服务校验 |
| skills | JSONB non-null `[]` | 最多50个字符串，每项80字符 |
| preferred_locations | JSONB non-null `[]` | 最多20项，每项80字符 |
| revision | bigint positive | CAS更新防丢失 |
| created_at, updated_at | timestamptz | UTC |

`PUT` create-if-absent通过唯一scope防并发重复；若已经创建返回409，不采用upsert覆盖。更新`WHERE tenant_id=? AND subject_id=? AND revision=?`后检查RowsAffected；同事务回读正确新版本。JSON数组需对象形状校验，不能让数组里混任意敏感对象。

### career_goals

| 字段 | 类型/约束 | 含义 |
|---|---|---|
| id, tenant_id, subject_id | UUID PK + scope | 多目标，而不是覆盖一条 |
| title | varchar(120) required | 目标名称 |
| target_role | varchar(120) required | 目标岗位 |
| target_date | varchar(10) nullable + ISO日历日期CHECK | 可无deadline；避免日期/时区序列化改变API字符串 |
| priority | varchar(16), high/medium/low | 优先级 |
| status | varchar(16), active/paused/completed | 用户控制状态 |
| notes | text non-null default '' | 4000字符上限 |
| revision, created_at, updated_at | 同上 | 乐观锁 |

D1索引：`(tenant_id,subject_id,created_at DESC,id DESC)`用于列表；状态统计使用该scope前缀。`(tenant_id,subject_id,status)`作为数据量增长后的测量优化候选，不声称已经建立。D1目标未被下游引用，支持确认后硬删除；D2增加关联前必须确定归档/引用约束，不能悄悄cascade删简历。

D1 dashboard只统计这两张已实现表；未实现模块count返回null。迁移up/down/再次up、唯一scope并发、乐观锁、跨subject/tenant都需要真实数据库验证；SQLite单测不替代PostgreSQL迁移验收。

## 3. 历史 D1 目标实体（非当前物理表/非完成声明）

| 实体 | 主关系与关键字段 | 不变量 |
|---|---|---|
| career_resume | owner scope、title、native_knowledge_id、active_version_id、goal links | 私有原生文档；来源不可指向他人共享文档而无明确授权 |
| career_resume_version | resume_id、version、source_file_ref/hash、structured_data、parser/version、status | 原始与结构化版本不可变；处理中/失败区别于ready |
| career_evidence | resource_type/id/version、native_knowledge_id/chunk_id、source_locator、quote_hash | 引用可回源和验证；实际文本只保存必要片段 |
| career_analysis | resume_version_id、rubric_version、issues/coverage、run_id | 诊断每条带evidence或missing标记 |
| career_job + job_version | title/company/source、source_text、requirements JSONB、version | JD变动不改变历史match |
| career_match | resume_version_id、job_version_id、weights/rubric、components/evidence/gaps、run_id | 总分由组件算出，unknown不当事实；非录用概率 |
| career_resume_suggestion | source_version_id、patch、rationale、evidence、decision/status、decided_at | pending→accepted/rejected；用户决策可审计 |
| career_resume_export | version_id、format、private_file_ref、expires_at、run_id | 下载scope校验；不在公共URL暴露简历 |
| career_interview | goal/resume_version/job_version、kind、rubric_version、state、run_id | 技术/项目/行为/HR有明确kind |
| career_interview_turn | session_id、sequence、question、answer、evidence、assessment | 历史不可静默重写；不使用未来答案 |
| career_roadmap | goal_id、version、start_date、days=30、time_budget、run_id | 再生成新版本并保留已完成事实 |
| career_skill + dependency | skill_id、prerequisite_id、roadmap_version_id | 同scope，无环，无自边 |
| career_learning_task | roadmap_version_id、skill_id、scheduled_date、estimate、status、resources | 完成必须有用户打卡事实，依赖可追溯 |
| career_checkin | task_id、occurred_at、notes、evidence | 幂等键防重复点击；不因计划变化删除 |
| career_application | job_version_id、resume_version_id、company、stage、applied_at | list/Kanban同表；有合法阶段迁移及revision |
| career_application_event | application_id、kind、scheduled_at、offer_details、todo/status | 面试/offer/待办和阶段分开，不丢历史 |
| career_memory_link | native_memory_id、career_source_type/id/version、consent_at、provider_ref | native为事实来源；未确认不可recall；来源授权再验证 |
| career_context_outbox | operation、provider、resource/version、idempotency_key、state、attempts、last_safe_error | 删除优先，重试不复活旧数据；无rawPII日志 |
| career_evaluation_dataset/version/case | synthetic/consent标识、questions、relevant_doc/chunk IDs、gold_citation_spans | 标注来源/版本固定；训练/评估泄漏可查 |
| career_evaluation_run/result | dataset_version、config/model/prompt/provider版本、metrics、sample结果、latency | 失败也保存；客观检索指标和主观评分分栏 |
| career_execution/attempt/event | agent/task kind、input refs、scope、state、deadline/cancel、output refs、error、timings | terminal不可重开；retry是新attempt；日志脱敏 |

## 4. 历史目标：长任务一致性

以下为原目标描述；当前按各模块 ledger/receipt/dispatcher 合同实现，不代表存在统一 career_execution/outbox 表或所有队列已部署。业务写入与outbox写入同事务。dispatcher读outbox送原生队列，幂等键防重；worker加载execution并核对资源revision/scope与删除标记。超时/取消形成终态，worker晚到结果不得覆盖。重试明确新attempt，保留失败错误码。数据库迁移不启动模型调用或外部同步。

## 5. 删除与保留目标及当前边界

当前私有 DB 模块有各自删除与级联验证；未向 provider 发布的内容不能以无副本冒充远端清除。以下全资产清理是完整产品目标，不声明所有索引/provider/备份已完成。档案/简历/记忆的“删除”不可只隐藏UI。需要资产清单：业务行、原文文件、native knowledge/chunks/vector、导出文件、provider副本、缓存、队列。删除首先产生tombstone/outbox并阻止读取，再逐目标删除和验证，最终返回completed/partial/failed并允许重试。备份保留策略单独告知，不能声称即时抹去离线备份。无授权不自动跨用户/租户删除。

## 6. 必须实现的数据库测试

- 同tenant不同subject、同subject不同tenant的读/写/list/count/delete/ID关联均隔离。
- 并发首次创建只有一份profile；两个相同revision更新只有一个成功。
- 注入owner字段被拒；条件缺scope的repository方法不暴露。
- 非法enum/日期/JSON形状/负revision/超长Unicode不进入持久层。
- migration up/down/up不破坏原生表；现有WeKnora功能回归；方言能力明确。
- 队列重复、进程重启、删除后迟到写、取消后迟到结果、provider故障恢复都验证终态。
