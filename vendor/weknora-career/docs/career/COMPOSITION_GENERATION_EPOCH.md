> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# 私有编排生成：披露 epoch 与兼容隔离（147）

内部修复，不发布上游漏洞或Issue。运行开关维持默认关闭，不涉及模型或真实私文发送。

## 新授权

owner/composition 全局（跨全部boundary）的 slot 保存单调 epoch 与 head。Issue在owner事务中绑定当前epoch/head；active head拒绝新预览。非成功终态必须指定当前head，prior_delivery_may_have_occurred从实际SendConsumedAt得出。同boundary成功后可取得新披露创建独立新方案，但旧预签预览失效。跨boundary（包括仅重存相同blocks）必须显式指定当前head，无论该head成功或非成功，保留真实发送warning并沿parent增加attempt，最多5次；不重置attempt为1。active head跨boundary同样拒绝。每次新run仍必须匹配当前boundary及原来源快照，不放宽source pin/CAS。

Confirm已消费同key恢复沿原分支执行，不与新epoch比较。未消费intent必须具备epoch；低层Create同样检查epoch/head/parent/实际warning，并与新run、receipt、intent消费原子推进epoch。即使两个预览都在发送前签发，也只允许第一个确认；第二个返回409 reason=generation_disclosure_stale，用户必须重新阅读披露、再次明确同意，绝不自动刷新后发送。

新增trusted Create字段均json:"-"，旧receipt fingerprint的字段顺序/序列化不变；模型digest和来源/member校验保持不变。

## 旧数据

旧未消费intent不回填猜测epoch，确认返回generation_disclosure_stale。旧已消费同key仍可恢复原run（原授权/来源检查继续适用）。

147对任何已有run的slot标legacy_blocked，不从多个root中按时间选一个“成功”来掩盖其他unknown。新发送返回409 reason=legacy_generation_history_blocked。Claim/ConsumeSend/ContinueSend/Reconcile在到期重派之前也要求slot存在、非legacy且head等于run；旧未发送queued/running停止为failed，不发任务、不消费send；已消费的running停止本地许可并记unknown，保留send_consumed_at及可能已执行标记，不能承诺撤回远端。generationLive同时防御该条件。成功终态及旧历史不改写。旧结果可按既有授权读取，active可取消，但取消不证明远端未执行，也不自动解除隔离。

当前没有解封HTTP、后台自动迁移或“删历史重试”操作。用户可保留/查看已有结果、继续非发送编辑；操作者必须保留全部run/receipt，逐个核对该slot的全部历史root、发送消费和未知结果。若未来需要恢复，必须另行授权并评审专用恢复迁移/交互，建立明确的风险披露和唯一head；在此之前同slot保持阻塞。不能通过猜parent、清receipt、重试、把unknown改成功或临时关闭校验恢复。此项目未部署时，合成测试schema可按测试生命周期整体销毁，不代表生产恢复方案。

迁移在锁中完成backfill；down锁定相关表并拒绝仍有run/intent/slot历史。源删除按既有级联清私文slot/intent/run，142 receipt墓碑保留。

## 验证状态

新增真实PG测试源码还覆盖相同blocks跨revision的active/unknown/success与legacy隔离、升级前unknown+queued/running（含已发送）在各worker入口不派发、不新send。新增真实PG测试源码覆盖预签A/B、active/unknown时旧B拒绝、fresh-parent warning、并发确认仅一个成功、成功后新方案、消费同key恢复、legacy多root保守隔离、源删除及receipt保留。旧retry/配额测试改为明确epoch绑定及不同slot的全owner配额；没有降低风险断言。共享fixtures装真实143+147，rollback测试先撤空依赖再验证142。

本工作树仅格式化与diff检查，未编译或运行任何测试，不声称已复现或修复验收通过。

## 历史恢复边界与界面提示

“已消费同key恢复”仅指不再受新epoch/legacy guard影响，并非跳过既有资格检查：intentView仍验证当前boundary/source，service仍Select当前模型配置。改变boundary或模型配置/可用资格后，旧intent Get/Confirm（含原key）可能返回409或现有模型不可用错误；不能宣称这种情况仍能靠旧确认请求恢复，也不能自动重新创建intent或发送。

已知run应通过只读分页历史List与单run Get找回；它们仍需owner/member/source可访问。界面应说明“旧确认已不适用于当前资料或模型，请从运行历史查看已有结果”；历史查看不代表授权新发送，unknown和legacy隔离也不因查看而解除。新发送只能独立重新披露并明确确认。

本次focused测试记录：parent报告session33541 exit1，slot新增用例通过，但history两子例因DB时区与public UTC的time.Time结构比较失败；本补丁只改公开时间断言为精确同instant，保留完整DB before/after结构相等断言。修订尚未复跑，整体未通过，vet未运行。
