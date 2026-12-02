# 原生用途与期限：实际验收

日期2026-11-06，范围[原生策略契约](MEMORY_USAGE_POLICY.md)。所有账号、正文、回答和模型响应为合成夹具；真实供应商/人工语义质量不在本次证据内。

## 迁移和实际接口

现有本地research应用库只读version168/dirty=false，所有私有活动任务为0。验证旧API18124/PID73976对应本任务二进制后SIGTERM，确认exec终态0和端口/进程消失；其他DB未升级。标准迁移得到169/dirty=false，不新建DB/表、不AutoMigrate/伪造版本。随后AUTO_MIGRATE=false。

最终新API18128/Vite16195部署禁用新投影/查询但保留旧清理责任。12个真实JWT/正式repo/service/原生Redis worker/localhost18126受控模型场景通过：

- 不带usage_policy的确认仍confirmed且正文可读，手选模型preview拒绝，无模型请求。
- 明确interview_practice策略确认、同键恢复策略相同；最终selected.usage_policy与当前snapshot精确一致，无recall依赖。
- 明确模型同意后成功1次，接收端model_input/messages SHA精确对应冻结预览；这批原生调用未增加OV embedding/chat计数。
- 仅learning_plan策略不能用于访谈；实际4秒用途期限后模型确认拒绝，正文仍可读，模型intent截止不越过native期限。
- 成功问题/合成回答后，先取得可用历史追问preview作为正控制。编辑同文清空策略，旧会话同操作拒绝；重新确认新修订仍不能恢复旧会话，新的会话可明确选择新修订。
- 旧输出仍本人只读；旧回执幂等恢复与新策略字段绑定分别验证。

第一次harness使用系统Python3.9，不能解析Go省略尾零的两位小数RFC3339，部分场景在时间解析处中断，已产生1次合成模型请求。改用既有docreader Python3.12.16后，在最终DB-clock二进制上完整12场景通过；没有改应用时间/期限或把初次中断计为全通过。

另启动同一最终binary API18130：配置完全没有career_openviking或keyfile，Redis DB9，仍用同一现有数据库。原生手选Model成功，input/messages逐字对应预览，OV模型计数不变。验证后停止该专用证明实例；主测试API保留清理责任。这不依赖“OV服务恰好仍在运行”的网络结果，应用根本没有远端配置/客户端。

## 真实浏览器

实际登录synthetic research账号，创建`SYNTHETIC_BROWSER_NATIVE_POLICY`候选：

1. 默认radio为“仅私有保存”，无用途许可，确认checkbox未选；[storage-only-default.png](evidence/native-memory-policy/storage-only-default.png)。沿原按钮确认后r2为storage-only。
2. 明确读最新→编辑同文→保存pending r3→再读最新。选择显式用途模式后3个用途checkbox都未选，保存仍需明确用途和确认。
3. 只勾选interview_practice，展示本地时间及准确UTC期限，其他2项未选，原保存确认仍未选；[explicit-purpose.png](evidence/native-memory-policy/explicit-purpose.png)。同一个保存按钮确认后r4，正文与r2逐字相同，显示唯一用途/期限；[confirmed-policy.png](evidence/native-memory-policy/confirmed-policy.png)。
4. 面试手选器中r4可选；过期、仅学习、storage-only和旧nil记录全部禁用，仍保留列表正文与原因。
5. 显式手选后最终消息准确包含usage_policy且无recall；模型checkbox初始未选，[model-policy-preview.png](evidence/native-memory-policy/model-policy-preview.png)。另行明确同意后运行debfade0成功，接收端精确消息仅1次；[manual-model-result.png](evidence/native-memory-policy/manual-model-result.png)。原文区间[0,20)逐字核对通过，不证明问题/评价质量；显式刷新会话r2有1条真实服务器问题，未自动作答。

## 最终检查与发现

- 全部Career仓储顺序运行261顶层PASS、0失败/跳过、148.011s。原并行运行曾与另一个全schema-race suite共用maintenance postgres，旧Answer测试全库pg_trigger计数期望3看见6；该次失败不计绿。并发suite结束后，同原断言3顺序复跑PASS，未降低断言/改生产来掩盖。
- 最终native+recallbridge -race：16顶层PASS、0失败/跳过、24.474s，包括10个native和6个桥接场景。覆盖旧schema nil策略、旧回执指纹、实际短DB期限、落后host时钟不续send/publish、projection越界/迁移退役及下行保护。临时schema0。
- 三个纯规则/domain/model包完整-race：45顶层PASS、0失败/跳过；16种实际原生请求组装（manual旧/recall旧/nativepolicy/policy+recall ×4API）逐字等于冻结messages，旧golden保持。
- 受影响handler/service/router/container测试及同范围Go vet通过，gofmt/diffcheck与最终API构建通过。一个兼容性缺陷经只读review找到：trusted可选策略若不omitempty会改变旧nil确认指纹；已修复并用显式pre169形状/已存receipt回归验证。host/PG微小偏差也已通过DB-clock生命周期修复，不放宽领域单调性规则。
- 前端85相关测试、完整type-check、生产build通过（7087modules/25.16s，仅既有大chunk提示）。local expectedUsagePolicies只做校验，执行adapter回归确认不会混入公开HTTP权限输入。

父Draft#38 head c71dfcb9a7d2d94fde468e773be12c609dc99483 / merge555eb5719d5fc6caa5f2eff105b127185916d739三条CI成功；完整日志frontend531+10主题/构建53.17s，backend1604顶层零失败/跳过，native90项required gate通过。它不覆盖新169 head；新PR CI另核对。

后续已核对 Draft [#39](https://github.com/u7-u7/weknora-career/pull/39) head `4230ff08851dcead959e98b8a4c6a3b182f7da15`、merge `d34a31b016f254bd8751fad58f75006da0bddbc7` 的三个准确源日志：[frontend](https://github.com/u7-u7/weknora-career/actions/runs/42099899713) 542+10主题测试、类型与构建通过；[backend](https://github.com/u7-u7/weknora-career/actions/runs/42099900078) 1622 顶层 Go PASS/0失败/跳过、原生解析9项通过；[native](https://github.com/u7-u7/weknora-career/actions/runs/42099899792) 90 required gate零失败/跳过。该结果仅对应 #39，不替代后续增量 CI。

机器结果见[native-memory-policy-results.json](evidence/native-memory-policy-results.json)。用途到期不是正文、备份/WAL或第三方副本擦除。学习/辅导实际消费端、真实模型/人工质量、Native/OV同条件评测、生成摘要/缓存清理及全产品恢复仍未完成，完整十模块目标不据此结束。
