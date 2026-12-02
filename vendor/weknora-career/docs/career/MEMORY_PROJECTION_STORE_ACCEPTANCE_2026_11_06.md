# 投影授权与持久清理协议：存储验收

核对日期：2026-11-06（设计开始于 11-05）。范围为 [存储协议](MEMORY_PROJECTION_STORE.md)，不包含尚未注册的应用网络执行器/API/页面。

## 实际环境

- 继续使用用户确认的现有本地 PostgreSQL，不创建新数据库。
- 首次用已接入原生向量的应用 DB 跑普通 schema 夹具时，旧 162 层尝试创建其 DB 级 `career_private.embedding_vectors`，与既有表冲突，测试未进入新 166 层。没有放宽迁移或使用 IF NOT EXISTS 掩盖冲突。
- 只读核对后改用同一实例既有 `postgres` 库（没有 Career 私有原生 schema / vector 扩展），沿用测试助手创建/回收随机 schema。测试安装真实 versioned migrations，不是 AutoMigrate；没有修改工作中应用的 public schema、原生索引或数据。
- 所有记忆、身份和观测都是合成夹具。Match/source 关联走现有正式仓储；远端观测由测试明确提供，**不是实际 OpenViking 删除证明**。本轮没有网络投影或真实供应商调用。

## 生命周期与权限

PostgreSQL 测试验证：

- 当前 confirmed 修订与独立明确同意；pending、用途/接收方错误、缺少同意不能获得发送。nonce 与 projection 的提交时双向匹配，直接插入 work 行不能取代已消费同意。
- 同租户另一用户、另一租户不能确认或撤销；带用户身份的上下文不能 Claim 内部工作。
- 相同请求恢复同一 generation；一个当前记忆/用途只能有一个 live generation。旧代 retire 后可在新的意向/确认下创建新代，旧回执不能恢复旧权限。
- 两个真正独立 Gorm/PG 连接并发确认、Claim、Consume：同一回执、一份 lease、仅一次返回可发送正文。接收方变化、已确认修订编辑、来源报告新修订、来源原件删除均拒绝旧上下文。
- 记忆、membership、用户、tenant 删除后 outbox 保留。发现并修复了租户删除后维护试图重建 quota 而触发 FK 的问题；维护现只锁已有 quota，缺锁不允许新发送，仍能处理 retired 清理。
- 全局发送关闭立即 retire；独立投影同意不能越过全局设置。额度为 0 不返回正文、不创建预留；额度恢复后消费一次；撤销/清理不退还可能发送，也不增加模型预留。
- 到期核验用真实 DB 时钟等待，不通过修改系统时钟制造到期；缺正文列、身份不可改、回执不可改、非空 down 拒绝及空 down/up 均验证。

## lease / 晚到状态的明确边界

受控状态测试覆盖：消费后撤销，absence 只能成为 observed_absent；旧 sender 后来补记已知完成也不发布、不 unretire。若旧确认在另一次清理取得 lease 后才到达，该次更早的 absence 仍不能 final；再取得 lease 做新核验后才可成为本协议的精确 Ref verified。

另一测试注入过期 lease，重新 Claim 后旧 lease 的 Matching/ack 不能发布；新 lease 不再次返回发送正文，只能重核对后恢复可用状态。调度/lease 的 SQL 故障注入只发生在隔离 schema，不能描述为已实测 API 崩溃或实际远端迟到写。本轮没有伪造应用数据来声称真实 OpenViking 工作流通过。

## 命令与结果

- 真实 PG 下 `go test -race -p 1 -count=1 -v ./internal/application/repository -run '^TestCareerProjection'`：最终代码 7 项顶层测试通过，0 失败/跳过，7.510s，含双连接并发和子场景。
- `go test -p 1 -count=1 -v ./internal/application/repository -run '^TestCareer'`：最终生产代码 238 项顶层测试通过，0 失败/跳过，106.222s；最后的测试断言与 JSON 隐藏字段补充由上述最终 race 复验覆盖。
- 第一次更宽的整个 repository 运行发现历史 160 回退测试未先移除新增的 166 guard（期望 3 个而实际 4 个）；修复历史测试先 down166，再保持其原三-send 边界，没有改成宽松断言。该次上游非 Career 的可选 PostgreSQL 场景有跳过，不把它计为全仓储 0 跳过通过。
- `go test -p 1 -count=1 ./internal/types ./internal/careermemory ./internal/infrastructure/careeropenviking` 通过；相关仓储/types/interfaces/客户端/记忆 `go vet` 通过。这些检查均在最终生产代码上完成；新 PR 的远端 CI 按其实际终态独立核对。
- 新增 Go 文件 gofmt、`git diff --check` 通过。没有修改前端，本轮不重复前端构建作为此存储切片的证明。

父分支 Draft #34 的准确 head `41f54ee8b9ef55e71ff0ed8869ef43f7d691a686`，merge `9e7bcf8` 到 `7388f01d9` 的 [CI run 42049491378](https://github.com/u7-u7/weknora-career/actions/runs/42049491378) 已成功，日志确认 499 递归前端测试、10 主题、完整类型及生产构建 1m9s。它不代替本存储切片的后端检查。

脱敏机器结果见 [memory-projection-store-results.json](evidence/memory-projection-store-results.json)。本机清理后测试临时 schema 为 0，数据库总数仍为 6；工作中应用的 public schema 未应用 166。

完整目标继续保留：真实 OpenViking 应用接线和浏览器同意、独立召回、完整删除/隔离、原生通用记忆用途与期限、真实模型、人工标注及 Native/OV 同条件评测仍未完成。
