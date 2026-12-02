# API v0.13：原件保留期限与自动清理

本增量使用迁移174，复用现有个人/租户所有权、删除图及清理责任。范围固定为 `sources/v1`：简历、JD原件及它们的全部级联依赖。独立投递、独立评测及无原件关联的其他资料不属于本策略。不是全资产保留策略，也不承诺备份、WAL、已下载文件或提供方副本被擦除。

## 路由与字段

以下路由位于 `/api/v1`，只接受正常Web用户和当前空间授权；机器API key继承默认拒绝。请求和返回均 no-store，不接受额外查询、未知/重复JSON字段或GET正文。

| 方法 | 路由 | 语义 |
|---|---|---|
| GET | `/career/retention-policy` | 返回scope、policy、progress、maintenance_available |
| PUT | `/career/retention-policy` | 保存期限并**停用**；不能通过此路由启用 |
| POST | `/career/retention-policy/previews` | 201，建立五分钟预览；不删除、不启用 |
| GET | `/career/retention-policy/previews/:preview_id` | 重建原预览时刻的全部到期原件及图，变化则409 |
| POST | `/career/retention-policy/previews/:preview_id/confirm` | 200，明确长期级联同意后按CAS启用；原请求重放只恢复回执 |

PUT和预览POST严格接受 `expected_revision`、`resume_days`、`job_days`。revision为非负整数；天数为0–3650整数，0表示该类不由策略清理。两个天数都是0可保存关闭，不能预览启用。年龄从 `career_documents.updated_at` 起算UTC N×24小时，打开查看不续期；写入新版本等操作更新该时间。不存在策略时读回revision0、enabled=false、两天数0。

确认严格接受 `expected_digest`（64位小写hex）、`explicit_automatic_cascade_consent:true`、`idempotency_key`（canonical UUID）。同意内容包含当前及将来符合期限的原件和完整依赖，不只当前预览清单。新启用要求 `career_retention.enabled:true`；部署默认false。服务关闭仍可读取、停用、恢复已消费的原回执。

预览返回id/scope/expected_revision/两期限/digest/created_at/expires_at及assets。每个asset包含target、title、last_updated_at、due_at、impact_counts、items和delivery_may_have_occurred。全部到期原件必须可完整展示，超限拒绝，不授权部分列表。固定预览时刻之后自然到期的资料不会混入旧图；修改原图或策略修订使确认失效。持久预览仅保存owner/设置/时间/hash及消费防重放事实，不保存标题、原文或完整图。

确认返回 `applied_revision` 与**当前**page。已停用后重放旧确认，其applied_revision仍是原启用修订，当前page则是较新停用修订；不能重新启用。异键、不同digest或过期/变图拒绝。消费回执有界保留，达到容量拒绝新增，不驱逐旧授权事实。

## 后台执行与进度

每事务一份到期原件；先owner quota后policy加锁，再按DB时钟核对有效期并复用删除图、根删除及不存在验证。停用与自动删除通过相同锁线性化；已开始并先获得锁的删除可能先于停用提交。持久同意用于擦除，因此后台不伪造Web身份，也不以原用户在线/仍为有效成员作为擦除前提。

后台按每个策略的单个无原文hash游标轮转，失败回滚后也推进位置，让其他到期原件有机会清理；环绕仍重试失败原件，不会把跳过记作成功。内部超时与父任务取消分别处理，失败只记录安全码和最近处理时间。

progress区分累计 `deleted_sources`、最近处理 `last_run_at`、安全失败码 `last_safe_code`、`pending_native_cleanup`、`pending_projection_cleanup` 与最近最多100条无原文事件。待处理项是责任数量，可能属于同一资产。数据库不存在验证与索引/远端擦除分别核对。预算预留、可能发送事实、幂等墓碑和远端清理outbox保留；事件截断不能截断授权记录。

页面独立显示期限草稿、完整图、长期同意与明确启用按钮；启用前checkbox默认未选。取消预览不启用。未知确认响应仅保留原请求恢复标识，立即清除原件标题和图，不自动重发。用户可核对并停用当前策略；结束未知请求核对必须读取比未知启用预期修订更新的停用版本，不能把较旧的disabled读数当作安全终态。清理服务无须模型/解析器可用，不调用模型、不消费模型预算。

## 错误与部署边界

401/403身份拒绝；404隐藏非owner对象；409修订或预览变化；422非法字段/容量；503部署或存储不可用。错误不回显SQL、正文、标题或密钥。未消费预览五分钟后可由独立本地维护删除，已消费回执不会按此TTL清除。

迁移174为非滚动升级：停止旧API/worker后迁移再启动。空历史可down；有策略/授权历史则拒绝破坏性回滚。备份/恢复识别174，quiet拒绝启用策略和未过期未消费预览；恢复首启维持部署开关关闭，不能把旧策略或旧在途模型任务当作新的发送/删除授权。参见[实施设计](../plans/2026-11-14-career-retention-design.md)与[实际验收](SOURCE_RETENTION_ACCEPTANCE_2026_11_15.md)。
