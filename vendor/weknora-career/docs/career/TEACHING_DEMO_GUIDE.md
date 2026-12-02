> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# WeKnora Career：教学大纲与可复验演示指引

文档检查：2026-10-30。定位是工程课程草案与合成验证指引，不是已录制课程、真实用户演示或已部署产品。本文未运行任何命令。

## 先说清楚这次能展示什么

可引用的集成快照为 `2075bbf8520f6e127505498b5cc5b5664c80a443`：590 个后端顶层测试、21 包 vet；对应前端验收记录为 344 Career tests、141 focused tests、focused types 与10项样式检查。范围及失败历史见 COMPOSITION_STATUS（参见公开验证说明），不能把数字说成全产品验收。这是历史基线，不涵盖后续原顺序提取文本 DOCX、155 记忆上下文或最新补丁；后续分范围验证应分别读取最新 exact SHA / 终态收据，不借用旧数字。

已有分范围证据：私有原件与真正原生 PDF/DOCX 解析、人工结构证据审阅、匹配覆盖、已确认内容编排稿、投递管理、受控面试任务链、人工30天路线和自报打卡、候选记忆确认、人工观测评测。

没有据此验收：签名 JWT 完整浏览器流程、干净 Docker 启动、真实 Redis 生命周期、真实模型业务质量、完整原件版式/图片还原、PDF 导出、完整简历改写、私有 BM25/RAG 问答、OpenViking、自动 AI 学习路线。人工标注不是 AI 自动产物；模型发送默认关闭，不为演示临时启用。

## 建议课程：每章都有可核对的工程证据

| 章节 | 教学目标与代码/合同 | 学员产物与不能越过的边界 |
|---|---|---|
| 1. 上游架构与二次开发 | [ARCHITECTURE](ARCHITECTURE.md)、Gin/dig 分层、Vue Career 路由 | 画出 handler/service/repository 边界；历史架构提议不能当最新事实 |
| 2. 个人数据隔离 | `types.CareerScopeFromContext`、`application/access`、136 私有来源 | 解释同租户 Bob 为何仍404；UUID、租户管理员权限不是私人数据权限 |
| 3. 文件与可追溯提取 | [PRIVATE_SERVICE](../../internal/infrastructure/careerparser/PRIVATE_SERVICE.md)、137/154、native HTTP fixture | 合成 PDF/DOCX→不可变版本→真实原生解析→文本/locator；partial/unknown 不伪造页码或完整覆盖 |
| 4. 证据结构与匹配 | STRUCTURE_STATUS（参见公开验证说明）、MATCH_STATUS（参见公开验证说明）、138/139 | 人工确认原文引用，区分已满足、缺少证据和真正差距；分数不是录用率 |
| 5. 简历编排与导出 | 140–144、[SOURCE_TEXT_DOCX_CONTRACT](SOURCE_TEXT_DOCX_CONTRACT.md) | 整个人工语义 block 编排；已确认 locked 内容不发模型但保留；编排稿与原顺序提取文本不同，不冒称完整简历 |
| 6. Agent 单次发送与面试 | [INTERVIEW_GENERATION_HTTP](INTERVIEW_GENERATION_HTTP.md)、[INTERVIEW_RUNTIME_WIRING](INTERVIEW_RUNTIME_WIRING.md)、146/148 | exact disclosure→显式同意→持久任务→未知结果不自动重投；受控 transport 只证协议，复盘评分仍主观 |
| 7. 私有计划与成长记忆 | [ROADMAP_PROGRESS_CONTRACT_V1](ROADMAP_PROGRESS_CONTRACT_V1.md)、[MEMORY_PRIVATE_CONTRACT_V1](MEMORY_PRIVATE_CONTRACT_V1.md) | 手填目标、任务 DAG、民用日期与容量、完成后冻结/撤销；打卡不等掌握；记忆编辑回 pending，确认不是事实认证 |
| 8. 评测的方法与局限 | [EVALUATION_CONTRACT_V1](EVALUATION_CONTRACT_V1.md)、153 | 人工数据集、完整 observed/not_observed、检索指标/coverage/null、人工引用支持分栏；provider标签/耗时未验证，不冒称实时 Native/OV 对比 |
| 9. 删除与可靠性 | 事务 owner 锁、CAS、opaque receipts、源删除级联 | 解释未知写入恢复和墓碑不可复活；DB absence 与未索引不同于向量/外部副本清除 |
| 10. 部署与验收设计 | [DATABASE](DATABASE.md)、上游 Docker 文档、实际测试日志 | 写部署检查单与失败报告，不将现有 Compose 文件或单测通过称为已部署/可发布 |

## 演示 A：本地合成原生解析与持久化测试

这是**后端自动化测试演示**，不是人工操作浏览器。只使用源码内合成夹具，不上传真实简历，不连接公司或生产数据库。

前置条件：已安装项目声明的 Go 及依赖、非 root 可运行的 PostgreSQL 工具、隔离 Python 环境具备 `docreader/pyproject.toml` 原生解析依赖，以及可用 loopback TCP/足够磁盘内存。缺依赖或连接被拒需停止记录，不自动联网安装、扩大权限或更换为 mock 成功。

已有脚本 `scripts/career/verify-private-extraction.sh` 创建独立临时 PG（固定 loopback 55448，端口冲突失败）、保存日志并停止自己进程，不使用现有生产 DSN。其包列表是历史子集，**不是当前所有新领域包的总验收脚本**；退出成功也不能声称本文全部模块通过。由操作者评估资源后手动设置已安装路径再运行：

```sh
# 仅示意变量名；先设置真实本地安装路径，勿把凭据粘入命令或日志。
# CAREER_PG_BINDIR / CAREER_NATIVE_PYTHON / GO_BIN
bash scripts/career/verify-private-extraction.sh
```

聚焦入口 `internal/router/career_extraction_integration_test.go` 的
`TestCareerExtractionNativeHTTPAndPersistentTaskFlow`：使用隔离 PG DSN 与原生 Python，启动真实私有解析服务；新 file JD fixture 为 `internal/router/testdata/career_jd_fixture.py`。成功路径接结构/匹配/受控面试/路线/记忆/评测 helper，删除原始来源后验证派生记录不可读。测试缺 DSN/Python 会 skip；**skip 不是通过**，日志必须保留 exact SHA、命令、退出码、跳过项和失败原文。

演示解说顺序：
1. 指明数据是合成的、当前用户 Alice 与同租户 Bob。
2. 看原始文件版本与成功 run 的实际 `document_kind`，不把文件 JD 伪装手工 JD。
3. 对比提取原文与引用位置；指出 partial/unknown 代表未验证范围。
4. 看人工审阅/CAS，读取数据库保存的来源，而不是客户端自报 hash。
5. 看重复请求原 key 恢复、错误 owner 拒绝、真实删除级联。
6. 对受控模型调用明确说“验证任务/授权协议，不证明模型质量，也没有调用外部付费模型”。

## 演示 B：后续真实 Web 走查脚本（尚待执行）

前置：独立已审查部署、正确迁移、合法 web 登录和租户会员、合成账户与资料、原生解析服务可用；不以伪造 Authorization、直接注入测试 context 或借用管理员账户代替真实身份。当前没有浏览器全链验收，不提供假 token 或假成功截图。

计划页面流程：`/career/profile` 手填档案 → `/career/resumes` 上传合成简历 → `/career/jobs` 手工/文件 JD → `/career/resume-analysis` 引用审阅 → `/career/match` 覆盖审阅 → `/career/resume-editor` 人工编排/批准与实际可用下载 → `/career/applications` 投递记录 → `/career/roadmap` 人工计划 → `/career/progress` 自报/撤销 → `/career/memory` 候选确认/编辑回 pending/删除 → `/career/evaluation` 人工数据集与观测。

每步分别记录真实 UI、成功 API、持久化刷新、错误流程和另一个私有用户拒绝。未配置模型的面试页面只展示 disabled 边界和历史读取，不能拿固定问题冒充 AI 面试。知识库/OV未达门禁时明确展示不可用，不把空页面说成完成。删除后的下载404、撤销打卡后的来源变化、未知请求不自动新key重投均必须实际验证。

## 演示 C：明确记忆上下文与整会话删除影响

这是新增的**真实产品路径说明及待执行 Web 走查**，不是声称已经完成浏览器演示。
合同以 [MEMORY_CONTEXT_CONTRACT_V1](MEMORY_CONTEXT_CONTRACT_V1.md) 为准；
持久边界见 MEMORY_CONTEXT_STORAGE_LEDGER（参见公开验证说明）。
已有分范围受控合成 native transport 证据核对了实际模型协议消息与冻结披露；
它使用合成材料和受控响应，不是真实模型业务质量、外部付费服务、真实用户
资料发送或浏览器验收。完整链与后续补丁以各自终态日志为准，不从局部通过推算。

1. `/career/memory` 新建候选，明确确认保存。编辑类别或正文产生新 pending
   修订，不能继承旧确认。来源可能是岗位需求、模型主观反馈或用户自报打卡，
   不能说成客观能力事实。`explicit_interview_context` 只表示存在意向、运行或
   已发布依赖；`delivery_may_have_occurred` 表示发送消费证据，不证明模型成功。
2. `/career/interview` 在已有私有会话选择 question/followup，最多选择5条
   **当前 confirmed 精确修订**。服务端重新读取正文与来源；revision/source变化
   则整体拒绝，不自动替换。review不能新增记忆授权，评分仍仅依据真实回答证据。
3. 获取发送预览不调用模型。V1披露完整最终 system/user 消息、输出格式要求、
   原文/问答、选中上下文、历史依赖标签与接收方。旧无记忆协议明确区别展示。
   每次默认未同意；核对后单独确认。模型服务默认 OFF，不为教学临时解除门禁。
   V1当前对原生 tokenizer 清理会改变的特殊输入（例如 `[INST]` / `[/INST]`）
   fail closed，预览返回 invalid_input且零发送；不静默改字，也不宣称任意文本可用。
4. 修改旧记忆、来源变化或撤销打卡后，旧会话标签可显示“历史已变化”，不把旧
   正文改成新事实。即使本次没有新选择，只要会话有已发布历史依赖，就仍使用V1
   完整披露并重新同意。真正源删除/失权仍硬拒，历史标签不是绕过权限的入口。
5. 未知确认保留原 intent/key，明确恢复原请求，不自动换键重投。历史中的
   context-deleted墓碑只显示安全ID/终态/可能发送风险，不重新构造原文或输出。
   本地取消/删除不承诺远端撤回、退款或遗忘。
6. 在简历/JD、匹配报告、学习计划、记忆删除/拒绝、面试会话六类根入口，先读
   **服务端删除影响预览**。它列出整个受影响会话（包含早期未使用记忆的问答）、
   关联计划/记忆及受影响编排/评测等叶对象，区分待消费意向、未知运行与真正已
   发布依赖；客户端不猜图，不把未知运行冒充已有本地问答。
7. 删除同意与发送同意完全分开，默认未勾选。核对ID、修订、创建时间、动作、
   数量和风险后才Apply。预览默认5分钟；图、CAS或会员状态变化返回409，重新
   读取/预览、重新勾选，不自动扩大删除。未知Apply保留原digest/key；原成功键
   恢复优先于过期检查，不因过期换键再次删除。
8. `db_absence_verified` 只覆盖声明并检查的私有数据库对象；`not_indexed`
   不等于清除了索引，`not_recalled` / `not_verified` 不等于远端已撤回或缓存已清。
   本地删除不能收回备份、WAL、已下载文件或远端模型收到的材料。

**容量与运维未闭合风险：** owner删除收据达到10000条会拒绝新的Apply，且不做
部分删除；原成功键恢复仍可用。超限时独立管理员隐私擦除流程尚未实现，不能
通过删收据、重置计数、直接SQL或改用旧入口冒充安全恢复。教学必须说明这一产品
缺口并保留真实错误，不演示不存在的自动清理。

## 部署/教学交付仍待完成

- 干净 Docker Compose 安装、升级/回退演练；154/155 必须停止旧 API/worker 的非滚动部署；155存在新对象/骨架/收据时拒绝DOWN，不能为了降级擦数据。
- 真 web 登录、隔离数据浏览器 E2E、页面截图、响应式及完整 build/types。
- 实际 queue/runtime 生命周期与故障演练；付费模型配置/真实资料发送须另有明确同意。
- 完整课程录制、可重复教学环境、最终 API/数据库汇编与 release 候选。
- 公开仓库、外部部署与发布仍待用户确认；本文不是发布许可。
