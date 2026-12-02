# 成长记忆投影：应用接线验收

日期：2026-11-06。对应 [接口/运行契约](MEMORY_PROJECTION_HTTP.md)。本增量接通真实应用，不把它扩大为完整记忆召回或真实模型质量验收。

## 实际应用与服务

- 新增专用本地 API 18118 / Vite 16189，使用既有合成 research 应用 PostgreSQL、既有 Redis。没有创建新应用数据库，没有覆盖正在运行的其他 API/前端或真实用户资料。
- 升级前只读核对 version165、dirty=false、无投影表；应用标准版本迁移以 AUTO_RECOVER_DIRTY=false 运行，结果166、dirty=false、存在投影表。之后恢复 AUTO_MIGRATE=false。没有手工伪造 migration version，也没有 AutoMigrate 建表。
- 连接已核对仍在监听的官方 OpenViking0.5.3 专用进程41143，使用其原有本机合成模型接收端18106。独立私有工作目录与 key文件在仓库外，0600；未使用真实供应商密钥、原始简历/JD或付费模型。
- 新功能默认配置省略时不启动网络；实际验收才对本专用 API 明确设置 endpoint/deployment/keyfile。

## 实际 HTTP 生命周期

真实登录 token + 正式 Career API、Go仓储/worker/HTTP客户端及官方 RAGFS/vector 服务验证：

1. pending记忆不获预览；先确认原生记忆不等于投影授权。
2. 预览固定准确正文、用途、期限和接收方；预览前后模型计数不变。
3. 未明确同意被拒绝；另一实际测试账户不能确认该意向或读取该代。
4. 独立确认202返回授权，同一键恢复原代；实际worker写入后ready/acknowledged，直接远端read逐字一致。
5. canonical memory的external_publication记录可能发生过投影发送，不继续声称never_published。
6. 本人撤销后本地不ready，实际Delete/Observe后精确Ref变为verified；额外直接read/stat返回NOT_FOUND，精确URI的query-less find无候选。
7. 新确认产生独立generation，不能复活旧代。实际写入第二代后，来源memory删除预览包含两代retire_projection及发送风险。
8. apply后原memory404，outbox两行保留且retire，实际远端第二代正文缺失，历史仍可读取。

上述脚本共记录12个场景，实际embedding从32→34，聊天仍0。它的另一账户为既有独立登录作用域，不冒充同租户测试；同租户Bob隔离由下方真实PG回归覆盖。

第一次脚本把pending revision1的拒绝误期望为409，实际422（修订下限），已改正期望后重新执行；该次创建的候选保留并用于随后浏览器流程，没有隐藏成“未发生写入”。

## 浏览器与进程重启

CUA实际登录合成research账户，页面完成：读取上述候选→勾选本地确认→显式读最新revision2→读取准确投影预览。外部同意checkbox初始未选、确认按钮禁用，截图 [preview.png](evidence/projection-runtime/preview.png)；仅这些本地/预览步骤未增加模型计数。

明确勾选并确认后，只读刷新看到“精确Ref正文/元数据/检索一致”；点击撤销看到待清理，再刷新看到限定范围的verified。此浏览器投影单独增加1次合成embedding（34→35），聊天0。页面reload恢复3代已撤销历史，未自动恢复预览或自动创建新授权。

核对专用API listener PID58046及其二进制后SIGTERM，确认对应exec终态0；重新启动同一专用binary得到PID59516。新进程只读API恢复三代retired/verified、ready=false，模型计数保持35。不是只重新创建HTTP客户端的“重启”。截图 [cleanup-restored.png](evidence/projection-runtime/cleanup-restored.png) 展示刷新恢复的历史状态。

本轮没有在真实写入中途杀API，因此不把上述稳定状态重启扩称为实际崩溃时未知写恢复测试。

## 回归与限制

- `go test -p 1 -count=1 -v ./internal/application/repository -run '^TestCareer'`：238个顶层PASS，0失败/跳过，127.614s，覆盖新增来源发送事实/删除图变更后的生产代码。
- `go test -race -p 1 -count=1 -v ./internal/application/service -run '^TestCareerProjectionWorker'`：最终7项PASS，0失败/跳过，3.378s；包括未知写不重发、真实短deadline、失效取消、停机补记、错误不当absence。
- config/container/router的Projection配置、默认关闭/无网络构造、机器key路由拒绝测试通过；相关config/repository/service/handler/router/container `go vet -p1`通过。
- 新的真实PG HTTP helper加入原生解析→记忆的正式回归链：另用临时独立PG测试harness调用**相同最终helper**，`go test -race ... -run '^TestCareerProjectionHTTPTemporaryPostgres$'`通过，6.509s；随后删除临时harness，临时schema剩余0。覆盖同租户Bob404、严格owner拒绝、独立确认、同键恢复、隐藏字段、部署暂停后仍可读取/撤销、发送后级联预览/retire和记录保留。它使用受控远端观测，不是官方OV结果。
- 原完整nativeHTTP测试本机尝试失败于解析子进程`resource.setrlimit(RLIMIT_AS,2GiB)`的macOS `ValueError: current limit exceeds maximum limit`，在进入新helper前中断。没有禁用限制或把该命令记为通过；新PR的Linux CI另核对。
- 前端41项相关测试（含9项新增）全部通过；完整type-check通过；生产build通过，7079modules/30.11s，仅既有大chunk提示。最后仅修正一条历史说明文案，未改变交互逻辑。
- 新API binary真实构建通过；Go文件gofmt与git diff --check通过。

机器证据见 [projection-runtime-results.json](evidence/projection-runtime-results.json)。本轮不证明：独立查询披露/预算与语义召回到模型、已生成父级摘要/缓存完整清理、真实供应商/人工质量、Native/OV同条件评测、干净Linux部署、备份/WAL/物理擦除。完整十模块目标继续保留。

父Draft#35 head c6073ed22496ffe366b1212f4879e5093426304b 的native run42069402078及backend run42069402131均已成功，准确merge0c41de18d31c20371835039cfdb054d8ad673b64。native日志确认91个顶层PASS、0失败/跳过，90项required gate及相同范围vet通过；backend完整日志确认verify_career完成、Go无失败/跳过、14项备份恢复及9项私有解析Python测试通过。它们不代替本增量head或真实OV验收。
