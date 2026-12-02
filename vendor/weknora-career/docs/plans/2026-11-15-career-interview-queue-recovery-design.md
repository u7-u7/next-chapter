# 面试未Claim派发恢复设计

沿用已批准的完整十项计划及既有PG单次发送协议，本次修复既有queued恢复活性；不增加新模型授权、数据库或发送重试语义。

## 真实负例

正常空会话/预览/确认产生PG queued；暂停队列，等待真实pending transport；短事务只读锁定当前SYN owner的`career_source_quotas`行，再以官方Asynq Inspector恢复该run队列。观察broker active而PG仍queued、lease/send均空，才SIGKILL app。释放原锁并正常重启，相同旧transport被归档。队列unpaused、runtime available、原deadline仍有效，跨过两个15秒cycle仍queued且无新增提供方/预算。归档保持，没有SQL写成功状态、改时间或删队列归档。

## 选择与不变量

采用原生Asynq默认的每次enqueue UUID作为transport ID；payload仍为原canonical run_id。其他选项不变：default queue、MaxRetry0、Timeout35s、Retention0。

- 不继续用稳定broker ID，否则归档阻塞仍存在。
- 不增加broker重试或删除旧archive，因为它们不能代替PG业务状态/发送事实。
- 不新增调度表/迁移；现有PG Claim/lease/ConsumeSend正是权威边界。

Reconcile先在owner锁下核对source/head/deadline，再仅返回queued且未消费的run；runtime还检查nil send、无lease、无possible delivery与未来deadline。即使旧/新transport并发，只有一个PG Claim能把queued改running；消费还要求原binding及唯一预算记录。正文在消费后才可能发送。running（包括未消费）、unknown、cancelled、failed、超时、成功和context-erased状态均不因broker副本变成新许可。

旧confirm恢复同intent/key/run，不推进epoch或生成新Nonce。已发送后进程崩溃按原真实30秒deadline及reconcile结算unknown；只读GET本身不结算。Native Redis pool/readiness和private task type-based日志/检查器边界保持。

## 成本与验证边界

暂停/拥塞时每15秒及每实例可能新增同run的transport副本，至原排队期限结束；每cycle最多100个PG候选。它不证明无限队列/规模或跨集群吞吐。不以副本数代替模型次数/费用。

必须验证：原归档保持时，同一未Claim run/原同意能恢复；多个transport/并发消费者只有一次提供方、一条reservation和一条问题；Claim后或已消费不再派发；取消/unknown/过期不派发；普通UUID不绕过private task type的观察/检查器屏蔽。使用真实PG/Redis/原生HTTP、本机SYN模型和原时钟；最终实际通过范围另记，不把本设计当验收通过。
