# 成长记忆独立投影授权与 outbox 存储

历史存储切片状态：166 迁移、受保护记录和仓储协议已实现。**该切片没有注册 HTTP API、后台网络执行器或页面。** 后续 [应用 worker/API/页面接线与实际验收](MEMORY_PROJECTION_HTTP.md) 已另行交付；本页保留存储切片自身范围和证据，当前完整缺口以接线文档为准。

设计见 [projection design](../plans/2026-11-05-career-memory-projection-design.md)。复用原有 `career_memories`、不可变 snapshot、来源状态和个人 UTC 请求预算，不新建数据库。

## 两个新增关系

- `career_memory_projection_intents`：服务端 nonce、typed owner、当前已确认记忆 ID/修订、正文 SHA-256、用途、绝对使用期限、接收方指纹/地址、身份快照、5 分钟确认期限及单次消费回执。
- `career_memory_projections`：确认后的一代 projection，同时作为持久 outbox。记录上述不可变授权、单次发送消费、原发送 token、已知写完成事实、当前 worker lease、调度与清理状态。不保存记忆正文、来源原文、供应商响应或密钥。

generation 等于 projection ID；后续适配器应按既有 `Ref{MemoryID,Revision,Generation}` 构造新路径。旧代不能覆盖新代，旧代撤销也不能删除新代。

用途限定 `interview_practice`、`learning_plan`、`career_coaching`，期限必须在当前 DB 时钟之后且最多 720 小时。确认只是用户授权，不证明记忆叙述是客观事实；原生通用记忆的用途/期限政策仍是独立未完成范围。

## 可信仓储端口

这些是内部 Go 命令，不是已开放的浏览器请求形状。接收方指纹、地址和请求键哈希由后续服务从可信配置/认证作用域重建，不能把客户端 owner、URI、指纹或 worker 观测作为权限。

| 方法 | 保证 |
|---|---|
| Prepare | 当前 active user/tenant/精确 membership、当前 confirmed 修订、确认号、来源未变化；返回准确短正文预览，持久行只有哈希 |
| Confirm | 独立 explicit confirm、有效 nonce、精确正文/来源/身份/接收方、全局发送允许；一个事务创建 projection 并消费 intent。相同键恢复原代；不同键冲突。恢复不重新发送或撤销 retirement |
| Revoke | 仅本人可撤销；不可逆 retire，保留精确旧 Ref 所需清理信息 |
| Resolve | 仅本人、正确用途/接收方、未过期、当前已确认修订和来源/身份；从 canonical DB 重建正文，不采用远端摘要。ready_at 只是观测，不能单独充当使用权限 |
| Claim / Work | 只接受无浏览器/机器身份的内部维护上下文；短事务和 `SKIP LOCKED` lease，重新核验当前状态；失效则 retire。接收方不匹配不返回可执行工作 |
| ConsumeWrite | 当前 lease、最新 canonical 校验、个人全局发送与 UTC 预算，在一个事务仅消费一次；并发或 lease 重取不重发正文 |
| Complete | 只记录有界可信观测，发布再次核验 canonical；旧 lease 不能发布。原 sender 可补记已确定的写完成事实，不能恢复权限 |

数据库回退保护也要求：新代与已消费的 intent 在提交时精确双向匹配；发送必须有当前个人预算预留和有效授权；授权身份字段不可变；retire、发送消费和写完成事实不能倒退。表和触发器函数向 PUBLIC 撤销权限。存储行不直接作为 HTTP DTO，JSON 序列化不会导出 owner/回执/worker 字段。

## 删除、失效与未知写

编辑/删除 canonical memory 会在同一事务 retire 其所有代。来源级联删除最终删除 memory 时也触发此路径。用户、membership、tenant 的状态/删除及全局发送关闭均能 retire。outbox 不随这些对象 cascade，否则原身份消失后将丢失远端清理责任。

复杂来源更新通过 `Resolve` / 后续周期 `Work` 的原有 source graph 复核拒绝并 retire，不粗暴撤销无关手写记忆。维护不会重建被 tenant 删除清掉的 source quota；缺少该锁记录只能进入 retired 清理，不能取出新发送正文。未消费的过期预览由有界维护清理，消费后的同意/发送事实保留。

`cleanup_state` 定义：

- none：尚未 retire。
- pending：需要删除/核对，或依赖不可用。
- observed_absent：当前精确 Ref 的正文、metadata、检索均被报告为不存在，但原发送仍可能晚到，不能结束周期任务。
- verified：未曾消费写，或取得本次清理 lease 前已确定原写结束，并取得该 Ref 的三项 absence。**它只表达本协议的精确 Ref 观测前提，不证明父级摘要、其他缓存、备份/WAL 或物理安全擦除。** 网络执行器不得把它扩称为整个服务完全删除证明。

lease 在取得时冻结“是否已知写完成”，不是用两个时钟时间猜先后。清理进行中才到达的旧写确认，不能使更早的 absence 变成最终核验；必须再取得 lease 做新的清理。已消费而结果未知的写即使观察到 absence，仍保留周期任务，避免删除后旧写再出现。

一次 `openviking_projection` 可能发送复用既有请求账本，占一次逻辑额度。此标记不是实际下游 embedding/VLM 次数或货币费用；关闭发送不阻断清理，不退回已经预留的可能发送。可选 interview-memory 设置仍由实际面试上下文层控制，投影授权不能代替后续模型调用同意。

## 回退与当前缺口

166 down 使用 NOWAIT 锁定相关关系，拒绝保留 intent/projection 或可能发送账本时回退，不静默丢弃同意与清理责任。空状态可以 down/up。实际调用采用短 DB 事务，HTTP 不应放在事务内；后续执行器需将 `Work` 用于发送前/在途校验，并为外部调用绑定 lease/使用期限与取消。

还缺少默认关闭的接收方配置及网络 worker、正式 API/页面、独立召回披露/预算、实际 v0.5.3 晚到写与来源删除联调、已生成摘要/缓存删除和完整质量评测。本切片没有调用真实模型或增加已完成产品声明。
