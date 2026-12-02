# 独立逐项文字改写

原有编排仅对完整块排序，模型不产生新文字。`operation:"rewrite"` 是单独的文字建议操作；空值/省略仍是旧排序。开启排序、确认布局、允许移动或确认来源均不等于改写或发送许可。

## 来源与选择

- 独立选择 1–20 个已确认的 `statement/description` 叙述条目；所选完整边界及其全部上下文成员须已确认。已确认但 `movable:false` 的块仍可单独选择改写。固定字段不返回为改写项；未分类内容不是自动识别/脱敏后的身份信息，用户仍须核对其中的敏感资料。
- 服务端按本人和固定来源重建完整块上下文、目标、基线与引用，不能使用客户端伪造原文或 source hash。原件引用逐字绑定真实提取文本；手工确认文字和已批准模型文字独立标识，不能称为原件事实。
- 原始来源、结构化条目与状态不变；建议不回写匹配分、记忆或共享知识库。JD 仅为相关性上下文，不能作为简历经历证据。
- 可显式选同一 composition、边界修订、来源 pins 的批准版本为 `base_approved_id`，继承其顺序及已批准文字。默认原始材料，绝不猜“最新版本”。

## API

路径均位于 `/api/v1/career`，要求活跃本人及精确成员关系，响应不可缓存，机器 key 不能操作。原排序请求省略所有新字段/query。

| 接口 | rewrite 输入/行为 |
|---|---|
| GET `/generation-capabilities?operation=rewrite` | 独立部署开关及允许的原生模型；不继承排序能力 |
| POST `/resume-compositions/:id/generation-intents` | `expected_revision`、`model_id`、`operation:"rewrite"`、`rewrite_target_ids`，可选 `base_approved_id` / `parent_run_id` / `include_rewrite_reason` |
| GET `/generation-intents/:id` | 读取同一个意向；未消费时完整 `messages` 和 `exact_payload`，已消费改写只保留安全元数据和 `run_id` |
| POST `/generation-intents/:id/confirm` | `approved:true`、稳定 `idempotency_key`，只消费该意向；不接受替代正文/owner/endpoint |
| GET `/composition-generations/:run_id` | 只读恢复持久化状态；新记录带 operation/targets/base |
| POST `/composition-generations/:run_id/cancel` | 本地取消，不能保证服务商撤回或退费 |
| GET `/resume-compositions/:id/generations?operation=rewrite` | 按操作隔离的历史；省略 operation 只返回旧排序 |
| GET `/composition-generations/:run_id/review?expected_operation=rewrite` | 精确来源/基线/原文单位、逐项新文本、固定未核实标志、服务端完整最终稿；可选 `revision` 只读历史 |
| PUT 同上（无 query） | `expected_operation:"rewrite"`、`expected_review_revision`、完整 `decisions:[{block_id,claim_id,status}]`；无客户端新正文 |
| POST `/composition-generations/:run_id/approved-versions` | `expected_operation:"rewrite"`、`review_revision`、`explicit_confirm:true`、稳定 `idempotency_key` |
| GET `/resume-compositions/:id/approved-versions?operation=all` | 显式基线/历史元数据；也可只选 rewrite；省略只返回排序 |
| GET `/approved-versions/:id?expected_operation=rewrite` | 已批准版本元数据，不返回内部原始 bytea |
| GET `/approved-versions/:id/text-preview?expected_operation=rewrite` | 完整冻结正文及其摘要，与版本绑定 |
| GET `/approved-versions/:id/export.docx` 或 `export.pdf` | rewrite 必须带 `expected_operation=rewrite`；旧排序省略参数，文件行为不变 |

旧客户端不能用缺少 operation 的排序审阅/批准/下载请求操作改写版本。历史选择本身不选择新的发送父任务；用户须通过明确动作确认已读取的同操作终态，再重新选择目标、模型及基线并取得新披露。

## 发送与不确定性

完整最终 system/user 消息含 JSON schema 约束，发送 checkbox 初始未选。数据可能包含组织、角色、日期等资料，不自动脱敏。四种现有原生文本协议复用冻结模型快照、私人调用标记和一次性 permit，无新 SDK、工具、隐藏云凭据回退或自动模型重试。拒绝 SDK 会改字的特殊 token 输入。

意向/运行绑定 operation、目标、明确基线、来源/边界、模型、payload 与完整消息协议摘要。新 rewrite 的 issue/confirm/claim/continue/complete/approve 核对原文件仍为当前版本；旧批准历史按原固定来源只读，删除原件后不再读取或下载。

复用原生队列和持久化 `ConsumeSend`：确认只排队，运行单独消费发送授权后才可能发模型。slot、head/parent 和五次尝试链按 operation 隔离，共享个人预算及活跃运行上限。rewrite 成功后可通过同操作最新父任务明确开始下一轮；每次都有新披露/同意，可能再次收费。

网络断连/进程丢失后的 consumed 运行不能自动重发。相同确认键只恢复原运行，即使发送配置已关闭；不再获得模型正文或新发送许可。取消只能停止本地后续处理，迟到结果不能发布。原始请求恢复信息不跨排序/改写使用；身份失效清正文，仅可保留不含正文的恢复标识。

## 引用、字面保护与语义局限

旧协议输出只允许准确 target/block ID、`proposed_text` 与 `evidence_links`；下方明确启用的v2另外要求逐项 `reason`。每个目标恰好一次，同块已提供单位的 Unicode 码点范围、quote 必须逐字匹配，映射覆盖全部非空白建议字符。输入最多 256 KiB、proposal 64 KiB、新文本合计 32 KiB、每项 4000 个字符；派生审阅数据最多 1 MiB，不静默截断。审阅只返回本项实际引用单位，完整块上下文保留在原文与发送披露中。

每项独立保持连续 ASCII 数字串和 ASCII 邮箱原字面的多重集；新增、删除、替换、重复或从其他条目/JD 借入数字/邮箱均拒绝。数字转中文、邮箱大小写改写等也不支持，避免误改确定字面。此规则不能证明数值的责任归属、单位、否定范围或整体语义不变。

`source_units.kind` 为 `original_quote`、`user_confirmed_text` 或 `user_approved_rewrite`。服务器固定 `semantic_support:"not_verified"`，模型不能把引用或自身判断变为事实验证。词集、数字和引用都存在，仍可能交换“谁做了什么”；用户必须逐条核对公司、角色、时间、否定、指标、术语和遗漏。真实模型质量与人工支持性评测另行验收。

### 175：逐项编辑理由

`include_rewrite_reason:true` 只适用于 `operation:"rewrite"`，冻结到意向和运行。省略或false保持原v1输入、完整消息、schema、摘要及旧回执字节；排序请求不接受这个字段。新UI的文字改写明确请求true，不会将旧历史猜成新协议。

true选择 `career-text-rewrite-input/v2` 与 `career-text-rewrite-final-messages/v2`。模型每项必须增加合法非空白纯文本 `reason`，1–600 Unicode码点；缺失、null、错误类型、控制/bidi字符、超限或额外字段使整份输出无效。解释只说明可见编辑目的，不提供隐藏推理链、不补造经历，也不证明语义等价。它和建议一样是未经核实的模型文字，UI以纯文本展示；旧历史缺少理由时明确未提供，不伪造默认解释。

理由参与私有proposal和审核重建，接受/拒绝/撤回仍作用于所选正文。理由不写入批准简历文档或PDF/DOCX内容摘要。来源、协议、模型、mode位或意向/运行绑定变化仍拒绝；相同确认键只恢复原运行，不再发模型。

175在现有 `career_composition_generation_intents` / `career_composition_generations` 表增加默认false列及操作约束，复用原不可变UPDATE围栏并增加消费时mode匹配。停止同库旧API/worker后升级；两表存在任何true记录时Down拒绝，包含未消费意向，不能清除历史制造回滚资格。不新建应用数据库。代码/迁移检查与准确镜像/浏览器/真实供应商证据分别记录。

## 审阅、版本与文件

逐项 pending/accepted/rejected，默认 pending。拒绝保留基线文字；接受仅采用文字，不升级原资格。保存决定后重新显示服务端合成的完整最终正文，再单独确认批准。批准前可恢复待定/拒绝并保存新审阅；批准后通过另一个版本撤销采用，旧版保持不可变。

批准记录冻结完整正文、基线、顺序、来源和摘要，计入与 proposal 共享的个人 16 MiB 容量。文档段落来源为 `source_literal`、`manual` 或 `user_accepted_model`，不把新文本写成原始 claim。下载前后重新核验权限和相同冻结正文；只将批准文字投影进文件，不包含 source IDs、owner、证据 hashes、JD、模型推理或调试数据。

新两格式标题为“用户批准文字稿”，带明确事实/完整性/版式边界说明；空模式保留旧排序标题、说明与字节行为。PDF 是新排版，不还原原文件。服务端正文预览摘要对应冻结正文，文件还包含模式说明标题和 PDF 页码。

## 部署与迁移

```yaml
career_rewrite_generation:
  enabled: false
  allowed_model_ids: []
  timeout_seconds: 30
```

需管理员显式启用并允许实际原生模型。迁移170扩展既有表/约束，未新建应用数据库；必须停止同库旧 API/worker 后升级。空 operation、nullable 文本和新增可信命令 omitempty 保留旧排序 JSON/回执；旧批准版本继续原文导出。down 发现 rewrite 意向、运行、slot 或批准正文会拒绝，不能静默丢失历史。

删除预览绑定真实发送阶段、proposal/review/批准正文摘要；消费发送、完成或审阅/批准后旧预览失效。最终级联删除验证正文、相关行、review 与 slot 已不存在，不把 opaque 回执、备份/WAL 或已下载副本称为被安全擦除。

`scripts/migrate.sh` 不再回显连接 URL/密码、插入密码到 Python 源码或降级显式 TLS。原生 CLI 输出不直接回放，失败保留退出码并给固定提示，version 仅允许规范版本文本；down 保留原生 stdin 确认，脚本不代答。上游 CLI 仍需 `-database` 参数，URL 会进入其 argv；此局限没有被日志修复消除。
