# Career API v0.12：独立整份模型诊断

状态：代码与指定受控检查增量；真实供应商质量、人工支持性、完整登录浏览器与部署验收仍另核。不得据此把完整目标第 2 项标为完成。v0.11 只读原文规则检查和人工结构审阅行为保持不变。

## 来源和完整覆盖

选择本人简历 document/version 及成功 extraction run。模型始终检查完整提取文本，不以结构候选的前 200 条或检索候选替代全文。可额外选择一个已保存的 structure/revision，默认不选，不发送未保存草稿。

独立 core manifest 按 rune `[start,end)` 完整覆盖原文；选中人工审阅时，再对其完整无损规范 JSON（全部 claims 和 diagnostics）建立独立 manifest。审阅 ID/revision/basis 单独绑定。人工文本、决定、origin/evidence_use 等语义字段不丢弃；原文与人工陈述不混为事实。

`plan.cores/text_runes/text_sha256` 对应原文，`review_cores/review_runes/review_text_sha256` 对应规范审阅。每片保留全部字面字符，超大段落也在 rune 边界切分；没有“只看首段”或静默截断。现有原文上界 1 MiB，人工审阅规范正文另限 1 MiB。实现对混合 Unicode 最大样本及完整 200 条人工内容做机械覆盖验证，不冒称真实语义质量。

每个 call 为 `leaf` 或 `summary`，channel 为 `original/user_review/aggregate`。所有 leaf 完成后，以固定全部 child 结果分层汇总，不丢候选、不悄悄 TopK。每个汇总节点单独确认。所有 finding 独立保留和分页读取，短摘要不代表其他问题不存在。

当前硬上界为 544 leaf/1087 个调用节点，正常短材料少量调用；上界不是自动授权次数。每个 profile 从同一冻结模型的已知上下文/输出限制推导保守消息字节预算，所有实际 messages 都验证容量。未知或过小窗口的模型不可用；不把字节或估算 token 当真实计费。供应商窗口拒绝、截断或过大输出都不产生成功报告。

## API

全部路径在 `/api/v1/career`。仅当前活动 Web 本人及精确成员关系；同租户管理员和 API key 没有隐式私有读取权限。请求严格拒绝未知/重复字段、null 必填值和尾随 JSON。响应与错误 no-store，来源删除或失效拒绝正文和引用。

| 方法/路径 | 行为 |
|---|---|
| GET `/diagnosis-capabilities` | 独立默认关闭、实际允许模型和已知 context profile |
| POST `/resumes/:id/versions/:version_id/model-diagnoses` | `{extraction_run_id,model_id,idempotency_key,review?:{structure_id,revision}}`；只建立完整计划，不发送 |
| GET 同来源 `/model-diagnoses?limit&offset` | 本人固定版本的报告历史 |
| GET `/model-diagnoses/:report_id` | 真实状态、两个 manifest、call metadata、摘要、决定修订；选中时提供 `review_text` 以便独立定位 |
| POST `/model-diagnoses/:report_id/calls/:call_id/intents` | 空对象；冻结一个就绪步骤的完整消息，创建/重读有效意向，无外发 |
| GET `/diagnosis-intents/:intent_id` | 未消费时完整 system/user messages、exact_payload、目的地、模型和到期；消费后只返回安全恢复元数据 |
| POST 同意向 `/confirm` | `{approved:true,idempotency_key}`；只授权并排队本 call，相同键恢复同一运行 |
| POST `/model-diagnoses/:report_id/cancel` | 空对象；取消后续处理和迟到发布，不承诺供应商撤回/退款 |
| GET `/model-diagnoses/:report_id/findings?limit&offset` | 所有已验证节点建议的分页合集，无列表截断冒充全文无问题 |
| GET `/model-diagnoses/:report_id/review?revision` | 省略读最新；未保存返回 revision 0/空 decisions；历史只读 |
| PUT 同上 | `{expected_review_revision,decisions:[{finding_id,status}]}`；稀疏 patch 只改所列项，省略沿用；保存完整不可变新快照 |

决定状态为 pending/accepted/dismissed。接受建议只记录个人决定，不修改原件、人工事实、匹配分、改写批准版本或记忆。新原件/新审阅不悄悄替换旧报告 pin。新诊断需新计划和独立同意。

## 每次发送和队列

报告读取、计划、披露和决定保存均不调用模型。用户必须逐次查看完整实际 messages 并确认；第一次“开始诊断”不能授权尚未知的汇总正文。所有请求显示实际模型、目的地和可能费用，不能以“已同意剩余全文”自动发送。

每次 leaf/summary 使用独立 call UUID，通过共享 `career_model_request_reservations` 的 `operation=diagnosis`、`run_id=call.id` 计入个人每日预算，不将整个报告只算一次。ConsumeSend 在 owner/source/current membership 锁定事务中验证持久同意、nonce、到期、消息/协议/模型摘要、个人凭据及发送许可，原子写 reservation 和 send marker；然后才能铸造一次性 native private permit。

原生四种文本协议复用冻结客户端，无 tools、隐藏重试、模型后备、缓存保留或新 SDK。Redis 只携带 canonical call UUID，MaxRetry(0)，不带正文/owner。普通异步与 Lite 执行器都注册专属处理器，任务观察/死信/错误/panic 不披露私有值。重复队列投递不再发送已消费调用。

消费前失去许可/来源或过期的步骤不发送；队列写入失败保留 unsent 状态供有效授权内恢复。消费后断连、超时、进程/lease 丢失且结果未知，记录 unknown 并保留 reservation，不能自动回到 queued。新尝试需新的明确同意，并提示旧调用可能已收到/收费。预算准入计数不是供应商实际账单。

报告状态为 draft/awaiting_consent/queued/running/complete/partial/failed/cancelled/expired。complete 要求选中的两个 manifest 全部 leaf 及必需汇总闭合且每个输出合法，最终数据库事务再检查来源/成员/许可/凭据和取消。任何漏片、未确认、unknown、失败或不完整输出都不能 complete。已完成提取文本检查不等于 OCR/原文件视觉内容完整，更不等于资历核验。

## 引用与显示

模型输出必须严格 JSON，完整 echo 本次 core 或全部 child IDs。输出只包含材料缺失/模糊/证据/一致性提示、建议和引用，不可指定确认、可信、owner 或录用概率。服务器重建每个引用的逐字 quote/hash、rune 范围和真实 PDF/DOCX locator。

`kind=original` 的引文对应原始提取文本；`kind=user_review` 对应 report.review_text 及固定审阅修订，不带 PDF 页码/Word 原件定位。前端也校验 hash/范围/字面内容后才高亮。缺失类文档提示可以没有引文，措辞只能是“本次材料未识别到”，不能捏造负面证据或推断本人没有能力。所有结果固定 `semantic_support=not_verified`，引用字面合法不是语义支持质量。

沿用原 `/career/resume-analysis`：规则检查旁显示独立模型诊断。可以没有候选集；保留结构草稿。切来源/账号、源失效或迟到响应均清旧私有状态；不自动下一次授权。界面恢复 report/call ID 和服务端进度，不把 localStorage 中正文当恢复权威。

## 173、删除和恢复

使用现有 PostgreSQL 正式迁移 173，不新建业务库；非滚动升级，先停同库旧 API/worker。独立 report/call/intent/review/receipt 表绑定 owner、来源和解析输出；原规则报告仍不持久保存。本文档定义的诊断正文容量为 owner 64 MiB，覆盖最多双来源/汇总的输入与结果；实际不足明确失败、不截正文换成功，历史决定也计入容量。

Source 删除级联清理全部报告派生正文；删除影响预览以 raw JSON 的 report/call/intent/review 集合摘要绑定状态及可能投递，旧预览在准入/完成/决定变化后失效。损坏或未来 JSON 也能进入删除流程，不先反序列化诊断。最小 opaque receipt 和请求 reservation 保留，不把数据库删除称为备份/WAL/已下载副本安全擦除。

Down 发现任何诊断或发送历史就拒绝。备份/恢复工具明确支持到 173，quiet 检查包括 queued/leased/sending 调用和有效未消费诊断意向；partial/unknown 仅作为历史恢复，导入 Redis 不成为新发送许可。恢复后仍默认不启用供应商。

```yaml
career_diagnosis_generation:
  enabled: false
  allowed_model_ids: []
  timeout_seconds: 30
```

默认独立开关、允许模型及个人设置共同控制。开启排序、改写、Agent、保存模型设置或确认人工结构，不会开启模型诊断发送。旧供应商密钥尚未撤销，本增量不调用真实提供方；真实费用、人工支持性及完整浏览器/Redis/Docker验收须另给直接证据。

## 当前指定检查结果与未测范围

- 新领域/原生模型包共 12 个顶层测试及其子场景，普通、race 和 vet 通过：包括 1 MiB 混合 Unicode 原文、近 1 MiB 合法 200-claim 人工审阅的完整双 coverage、原文与人工引用不混用、遗漏 child/伪引用拒绝、单次 permit 并发和四个原生文本协议的受控实际 wire 消息。
- 专属非 superuser PostgreSQL fixture 执行真实 173，9 个诊断顶层及多片/人工审阅子场景通过、无跳过：一次准入与重放、两连接竞争最后预算、报告/决定历史、同/跨租户、取消与偏好撤销晚到、迁移空 down/up/非空发送历史拒绝、坏 JSON 删除与 stale 预览、无效 owner 释放恢复头、数据库 complete INSERT/负 review ordinal 拒绝。
- 其中一个用例贯通真实 PostgreSQL、生产 handler/service、持久队列状态与受控原生 HTTP 序列化：计划和披露不发请求，确认只排队，worker 恰一次请求，重确认/重任务不重发，人工决定保存不调用模型。身份为合成 typed context，队列为受控 TaskEnqueuer；不是 JWT 浏览器、真实 Redis 或供应商质量证据。
- 后续状态读取和汇总推进只加载 call metadata/summary，不反复解码全部持久消息/结果；受影响的多片+完整审阅及 HTTP 原生调用两条 PG 流程独立复跑通过。已知收到但 `complete=false` 的输出明确为 failed/incomplete_output、报告 partial、可能已投递且保留预算，不误标网络投递 unknown；该边界另有实际 PG 用例通过。
- 随后补充源码删除后 missing call 的 Check 必须安全拒绝而非视为 live，该受影响 PG 单用例独立复跑通过；发布本已被级联阻断，此项保证 watcher 也能停止本地请求。
- 严格 HTTP/11 路由机器 key 拒绝、默认关闭/独立依赖图、worker Claim/Complete panic 安全错误、相同范围 vet 和 server 构建通过。Python 31 项备份边界通过，包含 173 新调用/意向 quiet 检查和未来版本拒绝。
- 相关前端 147 项通过；最终更严格的 profile/ordinal/完整意向输入对齐后，新模型诊断与旧结构审阅 46 项 smoke 和完整类型检查通过。两组存在重叠，不相加为独立总数。引用、高亮与来源失效由组件测试证明，不能替代真实浏览器。
- 先前 PG 运行因测试数据盘 SQLSTATE 53100 无空间失败；保留该失败事实，在资源恢复后才重新执行上述最终范围，不将其当作代码成功或 skipped pass。

真实供应商、换新密钥与费用上限、人工语义支持性、真实 JWT/浏览器和 Redis/进程故障/容器恢复仍待主 agent 实际验收。原件位置引用合法不证明建议正确，不据此完成整个十模块目标。
