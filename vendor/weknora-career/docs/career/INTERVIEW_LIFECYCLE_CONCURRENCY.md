> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Interview 146 生命周期并发验证补充

本切片只新增测试源码，不改变业务代码/146迁移/148生成实现，不调用模型。

- Answer事务已写但未提交时，End/Cancel/Delete使用旧revision，确认实际等待该事务PostgreSQL锁后提交winner；loser必须CAS冲突，原answer可按原key恢复。
- End/Cancel/Delete事务先写时，Answer确认实际锁等待后拒绝，不留下新answer receipt；删除后原Create key仍墓碑、不能重建session。
- 成员撤权事务未提交时，Answer在真实锁边等待；撤权提交后应Forbidden，不写answer/receipt，不改变session revision。
- syntheticInterviewQuestion仅为合成存储fixture，不证明真实问题生成或AI验收。

协调不依据sleep判断先后：使用pg_blocking_pids确认明确winner backend的阻塞边，随后才commit。8秒context/4秒观察期限用于测试失败终止，不作竞态正确性假设。

迁移边界：现有database包golang-migrate测试依赖独立完整数据库及整套上游迁移；repository interviewPG仅建隔离schema最小依赖，无现成等价的schema-scoped迁移器helper。本切片不复制全库迁移、修改环境或新增依赖，因此未新增真实迁移器down/up验收。原146测试外层Transaction不等于生产入口覆盖；仍应单独安排真实迁移器测试。

状态：仅gofmt和git diff --check，未编译/未执行；等待parent唯一测试窗口。不得将新增断言数量算为测试通过。
