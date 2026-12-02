# OpenViking 独立查询召回

这是投影后的独立查询许可层，接在[投影授权协议](MEMORY_PROJECTION_HTTP.md)之后。当前提供真实查询与本地重建候选；后续 [168面试消费端](INTERVIEW_RECALL_CONTEXT.md) 已允许本人显式选择候选，再单独预览/同意模型发送。路线等其他消费端尚未接通；查询成功永不自动授权模型发送。

## 固定范围与数据流

1. 本人选定1–5个同用途、同接收方且当前ready的投影代，输入准确查询文字和top-k（1–5）。query不为空，最多1000Unicode码点/4096字节，不自动改写或匿名化。
2. 服务端重新核验身份/精确membership、当前confirmed修订与固定来源、授权用途/期限/ready，返回5分钟预览及准确query、selected正文、目的地址。不调用embedding。
3. 单独明确同意后，事务中消费一次查询并预留个人一个逻辑请求额度。操作openviking_recall，model marker为openviking:接收方摘要；不是实际调用数或金额。全局发送禁止/额度不足时不派发。
4. 仅发送query及所选服务器构造的Ref URI数组给已配置OpenViking，read_content=false。不会重新发送记忆正文、来源原件，也不搜索整个个人空间后再悄悄过滤。
5. 远端只可返回这些精确Ref和有限score。越界、重复、过量、NaN/Inf拒绝；结果只保存projection ID/score，每次读取从canonical DB重建当前短记忆。不得使用远端摘要、引用文本或旧结果缓存作为权限。

网络在DB事务外，deadline=min(now+20秒,查询到期,所选grant期限)，每250ms复核持久授权；失效取消调用并拒绝迟到发布。未知结果仍可能执行或收费；同号恢复只读已有状态，不重发。新查询必须获取新预览并再次明确同意。

## 本人API

根路径 `/api/v1/career/memory-recalls`，仅活动web user和精确membership；机器key拒绝，响应no-store。不得提供owner、远端地址、URI、摘要或worker观测作为权限。

| 方法 | 路径 | 行为 |
|---|---|---|
| GET | `/capabilities` | 默认关闭；与既有operator投影配置共用，available/recall_available表示应用worker配置并运行，不代表模型健康/质量 |
| POST | `/intents` | 严格projection_ids、purpose、query、top_k；返回201 View准确预览 |
| POST | `/:recall_id/send` | 严格explicit_confirm=true、idempotency_key；首次可能发出查询，之后只返回已有状态；200 Result |
| GET | `/:recall_id` | 只读Result，当前来源/授权全部重核，不调用embedding |
| GET | 根路径 | 无query参数；`{items:View[]}`最多20条当前有效历史 |
| DELETE | `/:recall_id` | 严格空JSON{}；删除本地query和候选引用，不删除projection、不撤回远端已收到的查询 |

View字段：id、query、purpose、destination、top_k、status（awaiting_consent/sending/succeeded/unknown）、error_code、delivery_may_have_occurred、created_at、expires_at、selected。每个selected仅projection_id、memory_id、memory_revision、kind、content、use_until。Result为query:View、available、reason、hits（上述本地Memory字段加实际score）。不返回owner、secret、预算键或原始远端响应。

用途为interview_practice/learning_plan/career_coaching。当前查询授权不会绕过个人全局模型发送设置，也不隐式设置allow_interview_memory。后续模型上下文消费端仍需独立gate。分数不假定0–1，不是语义准确率、技能证据或录用概率。

## 失效、删除与TTL

迁移167添加query/selection关系，复用现有本地PostgreSQL和预算，不新建DB。query/结果有效5分钟：到期立即拒绝读取或发送；本人Issue/Recent和独立本地janitor分批清理记录。janitor在远端配置被禁用/移除时仍可运行；每次最多100行，正常10秒、错误20秒重试。因此不承诺任意规模下物理行精确在第300秒消失，更不承诺备份/WAL/下游日志擦除。

投影retire、memory编辑/删除、选定来源变更、用户/membership/tenant失效或个人全局发送关闭会擦除关联query。复杂来源变更在当前canonical遍历中发现；任一选择失效，整份query失效。删除预览新增memory_recall/delete及可能发送风险，apply实际验证query不再存在。budget不会因query删除而退回；现有整个tenant销毁的预算FK清除政策不在此增量重写。

前端准确预览、同意初始未勾选、未知请求保留同号同键、显式只读核对、到期清空结果/历史正文。用户仍在编辑的本地输入是独立草稿；它在身份/访问变化或离开组件时清除，不落localStorage。当前只显示前20代中可选授权；没有静默扩大查询范围的fallback。

页面显示召回预览、结果或历史时，切回页面和可见期间每约 5 秒只读核对当前授权。
读取失败时清除旧候选与历史。授权变化会清空失效内容与对应的成功提示。实测远端
停机、原生记忆和关键词检索可用及恢复后精确清理，见[故障验收](OPENVIKING_OUTAGE_RECALL_ACCEPTANCE_2026_11_19.md)。

设计见[查询召回设计](../plans/2026-11-06-career-memory-recall-design.md)，查询阶段实际验证见[验收记录](MEMORY_RECALL_ACCEPTANCE_2026_11_06.md)；后续 [面试闭环](INTERVIEW_RECALL_ACCEPTANCE_2026_11_06.md) 有独立证据。其他消费端、已生成摘要/缓存完整清理、真实供应商及人工质量/同条件评测仍待完成。

## 169原生策略前提

projection的canonical重核会检查[原生用途/期限](MEMORY_USAGE_POLICY.md)；缺失/过期/用途不符不能成为查询范围。Result/selected的Memory DTO可包含只读usage_policy，供前端精确校验模型最终披露；客户端不能把该字段提交到selected_memories作为权限。旧query/旧grant不因原生新确认自动复活。
