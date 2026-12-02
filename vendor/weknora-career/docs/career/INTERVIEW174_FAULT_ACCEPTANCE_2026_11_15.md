# 面试174容器故障与只读恢复验收

日期：2026-11-15。对应第5.2/10.4项，复用保留的独立174卷，正常JWT、正式HTTP、真实PostgreSQL/Redis/worker及浏览器。原173实例未修改。全部材料和模型响应为 **SYNTHETIC**，真实供应商请求0；旧密钥未撤销，不据此完成真实模型质量或十模块目标。

## 准确代码和镜像

收件后App崩溃、Redis重启、问答复盘、最初响应丢失和领取前负例使用原333 App/727 UI。领取前恢复正例、新取消UI及最终冷重启使用新版App/UI，都由干净提交 `3314da5f70c027c41373b934bb269a230e7c074f` 的 `git archive` 构建。reader沿用85dd，卷、JWT/AES、模型选择、来源及已记录响应不重置。

| 角色 | 准确镜像ID |
|---|---|
| App | `sha256:edf478a30206905ab95465ee5dadfc63393ac7437cd7cb66b15279fef532ef03` |
| UI | `sha256:c4f27016ac7d7fcb6fb39e9ed290a03dd7d94b933816460e1845d7b65168b3b7` |
| private-reader | `sha256:7b98028369b3dbba5760b711003b7da7b45255865f49b8f8b4157a050db1bb0c` |

App archive SHA256为 `bd2146c8882f496fbde0752c16033be1be0eeef0437969f5ecf984488808d857`，UI archive为 `af92dd20d7d554379ed753ad75870073be5299f367a9bb9f8f77083af641d8e0`。标准Dockerfile保留默认原生组件，linux/arm64，前端生产构建成功，现有chunk警告保留。下述源码/文档补记不意味着重跑此前85dd的整套OV恢复或333的PDF矩阵。

## 实际故障和结果

专属私有YAML只启用面试生成、只允许一个回环SYN模型；个人凭据也是SYN值。真实DOCX解析保留 `😀é` 和字面 `<b>`，再经正规人工r2确认；浏览器回答中HTML只作为文字显示。

| 场景 | 注入及实际观察 |
|---|---|
| 已发送后App崩溃 | 收件计数1、PG running/已消费许可和预算1均已观察后，SIGKILL App，退出137且非OOM。保留原45秒响应，重启后真实lease/deadline/reconcile收敛unknown；会话r1/0消息、output409、原确认同run，不自动重发。 |
| unknown后的新尝试 | 新预览和新同意创建attempt2，保留父run及可能发送警告；成功一次，r2/第一问题。累计请求/预算2。 |
| 在途Redis重启 | 第3次实际收件后重启专属Redis，server run_id改变；该追问单次成功，r4/3消息，Unicode引用准确，原确认不增发。此例不表示所有断线都会成功。 |
| 回答/结束/复盘 | 浏览器提交两次真实SYN回答、明确结束到r6，再独立确认复盘；第四次模型请求。实际0/4和证据不足null分别展示；复盘不改r6/4消息。主观分数不代表客观能力。 |
| 确认响应丢失 | CDP在真实202返回后切断浏览器响应，保留原intent/key。第5次请求实际超时到unknown；页面明确恢复原确认，仍同run，无新增发送。此轮没有及时取消，不能算取消成功用例。 |
| 发送后取消响应丢失 | 新独立同意的attempt2实际收件后，正常页面确认取消；截获真实200及cancelled/可能发送后才丢弃响应。页面结果未知；服务端仍cancelled、无问题输出，45秒迟到响应不发布。累计6请求/6预算。 |
| 领取前崩溃，旧代码负例 | 官方Inspector确认精确任务pending后，用只读owner行锁阻止PG Claim，真实broker active时PG仍queued/null lease/null send且期限未到。SIGKILL后释放锁；重启后旧TaskID归档，服务ready/队列未暂停、连续33秒超过两个reconcile周期仍queued，期限未到，6请求/预算不变。未删除归档、改时间或业务状态。 |
| 同一故障，修复后 | 新正常确认的run重复上述故障，并在active时精确暂停队列。旧UUID归档保留；重启后原queued run出现新UUID传输，仍未发送。随后解除暂停，原run成功，累计只从6到7请求/预算，r2/1问题，原确认仍同ID；重复副本ACK后队列空闲，额外16秒无增发。 |
| 新UI只读取消恢复 | 队列暂停时正常确认一条新HR run；页面正常取消，验证真实200/cancelled/未发送后丢弃响应。未知期间点击会话取消不会打开确认框；只读核对后旧未知提示消失、显示cancelled，会话确认框能打开，再明确关闭并正常离开页面，无草稿丢失提示。取消的传输副本正常ACK，请求/预算仍7。 |

第一次领取前准备因只读锁的60秒上限先释放，未做预定崩溃；该run正常取消后自然timed_out，保留记录，**不计入故障负例**。双进程首次启动因Docker共享网络模式不接受hostname参数而失败，未创建第二个容器/发送；去掉该参数后正常启动。浏览器一处等待使用了错误显示文案，超时后只读核对实际“已关闭”，未重复写请求。

## 两个实际修复

1. **领取前归档会堵住固定TaskID。** runtime不再显式指定Asynq TaskID，使用其v0.26.0默认新UUID；业务run、intent、幂等键、lease、deadline及唯一预算仍由原PG事务控制。running、consumed、unknown或终态不能重新获得发送许可；新UUID不是新同意。见[设计及边界](../plans/2026-11-15-career-interview-queue-recovery-design.md)。
2. **取消未知读回后父页仍阻塞、旧提示残留。** 旧watch没有追踪单独清除的cancelUnknown。改为watch实际busy/blocking computed，并在成功只读核对后更新提示；保留其他会话的原确认恢复键。两个回归先失败后通过，新UI真实浏览器也验证父页解除阻塞。

仅靠两个pending不能证明跨进程竞争。本轮确实启动两个相同镜像进程、分别检查8080/8081健康和有权能力接口、共享PG/Redis，随后观察副本单次完成；但共享网络也共享hostname，官方server观察仅捕获一个active任务，**没有证明两个进程同时进入Claim**。不能把它记为双进程竞争/规模测试通过。另一次Reconcile返回的queued快照可能在其他进程Claim后才enqueue；不变量是无第二正文/预算/输出，而不是running后绝无传输副本。

## 同日追加：受控双进程Claim竞争

后续独立验收复用相同3314 App/UI与85dd reader，**没有改产品执行代码或重建镜像**。新SYN账号、真实DOCX解析/r2来源、正规个人SYN凭据和逐次确认；旧账号的7次预算、发送关闭与旧归档保持。下方收据补此前缺失的跨进程竞争，旧[初批机器摘要](evidence/2026-11-15/interview174-fault-proof.json)中的false保留其当时含义。

- 两个真实App进程共享原PG/Redis，各自设置 `PGAPPNAME=career-claim-primary/secondary`。GORM的现有DSN未覆盖application_name，原pgx读取该环境；实际pg_stat_activity观察到两种连接，8080/8081健康及有权能力接口均ready。原生core/shared池各配置并实测为1，共12个官方Asynq server，不把此容量配置当默认8/6的负载结论。
- 首次准备在确认发送前触发2GiB VM的系统OOM，主进程137/OOMKilled，内核日志确认。保留失败状态后添加临时2GiB swap并恢复原进程，不修改持久VM配置。首轮队列瞬时状态断言未满足，锁已释放；原run后来单次成功（1请求/1预算），**未取得双Claim证据，未算通过**。
- 下一轮新会话、新正规预览和确认：队列暂停、没有active任务时持有只读owner行锁，先观察两个后台Reconcile waiter，PG PID分别1434/1437。解除暂停后先捕获primary新增waiter1436；短SIGSTOP该进程，使用官方Asynq Client仅向原已确认且仍queued/null lease/null send、期限未到的run注入**一份** canonical duplicate。类型、payload、MaxRetry0/Timeout35s/Retention0与runtime相同；不创建业务授权、不修改原时间/状态、不删旧归档。
- 第二进程领取副本后，同一SQL快照中：primary的1434/1436、secondary的1437/1433四个不同backend都在owner锁等待，原baseline PID和query_start均仍存在。`pg_blocking_pids`递归路径全部通向操作事务；两个canonical传输同时active，而PG仍queued/未消费/无lease。最早sweep query年龄只有**1.475940秒**，未靠超过10秒的reconcile超时或过期readiness制造现象。一个进程只有一个Reconcile loop；暂停时记录的sweep仍在，再新增的waiter与任务活动共同证明两边确实竞争Claim。
- 释放操作事务并SIGCONT所有暂停进程后，原run单次成功，仅新增1正文请求/1reservation/1问题，会话r2；原confirm仍同ID，重复副本ACK，另观察16秒不增发。Claim仍按原规则生成lease和收紧执行deadline，**未人工改时钟或授权**。两轮总计2请求/2预算，不把准备失败的那次调用隐去。
- 关闭个人发送、个人凭据blocked并停止secondary；其余六服务全部停止再启动，新PID下两会话/两run/完整历史/输出/偏好/凭据JSON相等，总2请求/预算不变；旧账号仍7/OFF，旧归档不变。最后stock YAML SHA复核、五服务停机保卷、夹具/secondary/两个转发/2GiB swap清理，原173五服务healthy。本轮无UI改动或新浏览器验收，不重复累计659项或原截图。

[追加脱敏机器收据](evidence/2026-11-15/interview174-concurrency-proof.json)保留四个waiter及时间。这个实验验证**受控人工重复投递、短进程调度暂停下的PG单次发送边界**；不证明自然副本的公平分发、大规模吞吐、任意长暂停的活性或真实供应商质量/费用。首批未捕获双Claim的限制没有被倒填为通过。

## 检查、冷重启及收尾

- 三个面试包runtime/worker/model的 `go test -race` 和同范围vet通过，指定router任务隐私及container构造/接线检查通过。host Go1.26.0，链接器既有重复`-lc++`警告保留；没有新业务库或迁移。
- CI相同git pathspec的45个Career文件：**659 pass / 0 fail / 0 skip**，完整前端类型检查通过；标准Docker前端构建通过。新TaskID筛选及两个UI回归均有先失败再通过记录，未把单测替代broker或浏览器证据。
- 正常API关闭个人发送、凭据设blocked；六个服务全部停止再依次启动，同容器ID/新PID。原JWT下 **6会话/10run、输出200或409、历史、偏好及凭据完整JSON相等**，累计7请求/7预算，无自动增发。十run为4 succeeded、2 unknown、2 cancelled、2 timed_out。浏览器冷启动也读到发送关闭、预算7及原cancelled记录。
- 最终恢复镜像内stock YAML（SHA与准确源码相等、无operator挂载），能力不可用。部署目标从1个变为0，个人blocked存储记录和加密可用状态保持；这个有意的配置差异不能拿全target列表不等冒充凭据丢失。
- 第二worker停止并移除、夹具移除、五服务停机保卷，两个SSH转发及6GiB临时swap清理、构建器停止、浏览器25结束。原173五服务仍healthy；原checkout的既有Dockerfile及GET_JOBS文档改动未动。

[脱敏机器摘要](evidence/2026-11-15/interview174-fault-proof.json)；授权、JWT、密钥、原确认键和原始私人响应仅留在专属0600验收目录，不进入仓库。

复盘截图来自上述333/727阶段：[实际0分](evidence/2026-11-15/interview174-review-zero.png)、[证据不足null](evidence/2026-11-15/interview174-review-insufficient.png)。

![只读核对后提示与取消状态一致](evidence/2026-11-15/interview174-cancel-recovered.png)

## 仍未验证

本轮不是四类真实供应商多轮质量、退款/撤回、全故障/身份交错、自然副本公平分发/规模、繁忙备份恢复或货币成本验收。受控双进程Claim只按上节追加范围通过。暂停/拥堵期间每实例每15秒可能积累原run的传输副本；有真实期限和每轮100行扫描限制，尚无大规模公平性/队列成本结论。unknown不会自动重发，新的尝试必须新预览和同意，原预算不退还。真实密钥轮换、费用上限、人工标注及Native/OV同条件质量仍待；PR #45/#46保持正式未合并，#4–#44已合并main。
