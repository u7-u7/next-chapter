# 独立查询召回：实际验收

日期2026-11-06，对应[查询接口](MEMORY_RECALL_HTTP.md)。本增量提供已投影记忆的真实查询、本地重建候选与独立同意；**还没有模型上下文消费闭环**。所有记忆/query/模型输出为合成夹具，不能当语义质量或人工评测。

## PostgreSQL与应用

沿用既有本地synthetic research库，没有新建DB。新专用API18120、Vite16191复用已配置的独立OpenViking0.5.3及本机18106合成模型端点。升级前实际version166/dirty=false/无recall表；标准版本迁移、AUTO_RECOVER_DIRTY=false后167/dirty=false。随后恢复AUTO_MIGRATE=false；未AutoMigrate或伪造版本。

迁移167记录query/选择/ID分数，不存记忆正文。独立UTC预算operation=openviking_recall；数据到期、查询删除、来源撤销不退回可能发送。整个tenant销毁沿用现有预算FK清除政策，本增量未创建另一份预算数据库。

## 精确远端范围

官方0.5.3安装源码FindRequest.target_uri明确支持string数组。新FindSelected一次请求发送query与1–5个服务器构造的immutable URI，read_content=false；不以全空间top-k再过滤代替限定范围。

- 常规客户端`go test -race -p1 -count=1 -v ./internal/infrastructure/careeropenviking`：9个顶层PASS，0失败/跳过，1.704s。
- 独立tag `career_openviking` 的 `TestOpenVikingNativeSelectedRefs`：真实PID41143/真实RAGFS和向量引擎PASS，包2.841s。三条同owner合成文件：基线能找三条，单选只返回一条，双选只返回对应两条，第三条排除。两次精确查询恰增2次合成embedding。样本写入和基线查询另计，不冒充无成本。
- 错误Ref、重复/越界/过量/NaN/Inf候选拒绝；服务层另有边界检查。客户端不读取/传递远端正文。

## 真实应用HTTP与浏览器

新API真实JWT/正式repo/service/client/官方OV执行11个场景：准确query/selected正文预览；预览无embedding；未勾选拒绝；另一既有测试登录作用域404；明确同意后恰一次真实查询；未选同owner投影排除；返回body逐字等于本地当前confirmed正文；相同/不同key重复send与GET均不重查；用途不符拒绝；source编辑后旧query404；来源删除预览包含memory_recall/delete及风险，apply后query消失而projection清理保留。另一登录作用域不冒称同租户；同租户Bob和跨租户隔离另由真实PG回归覆盖。

实际浏览器登录后：

- 从当前ready投影选择一代，输入含`<b>`、emoji和组合字符的query；51个码点保持原样，DOM实际b标签数量0。
- 独立查询预览展示准确query、目的地址、用途、范围内当前正文和有效期；checkbox初始未选、发送按钮禁用。见[preview.png](evidence/memory-recall/preview.png)。此前输入/选择/预览未增加模型计数。
- 勾选并明确同意后，返回一条当前canonical候选及实际score0.6029174327850342；不把score当概率/质量。见[result.png](evidence/memory-recall/result.png)。本次发送恰增一次合成embedding，聊天0。
- 只读再核对、页面reload后从历史只读恢复同一query，模型计数不变，没有自动查询或模型上下文发送。
- 实际到期后页面自动清除结果/历史正文，显示“查询或投影已到期”；见[expired.png](evidence/memory-recall/expired.png)。该页面的本地计时器只清理缓存，不轮询或发送。

## 真实五分钟离线清理与进程重启

第一条已完成query到期时间17:45:55.692162 UTC。只读SQL在17:45:36.190550观察query=1、selection=1、budget=1；没有修改时间/调度，也没有其后调用query/history API来触发owner purge。17:47:38.514810再用只读SQL观察query=0、selection=0、budget=1，证明后台本地janitor已执行。不是缩短TTL的假数据，也不声称精确第300秒物理擦除。浏览器先前载入的历史亦按真实TTL本地清空。

另建一条独立合成memory/projection及成功query，保存其receipt和计数。核对专用listener PID65867及二进制后SIGTERM，原exec终态0；同一binary重启得到PID68115。只读结果恢复当前正文；同确认号/同键send仍只读原结果，模型计数保持不变。未在实际在途查询中杀API，因此不声称真实crash/delivery-unknown矩阵已验收。

## 自动回归

- 真PG `go test -p1 -count=1 -v ./internal/application/repository -run '^TestCareer'`：245顶层PASS，0失败/跳过，113.828s。
- 真PG `-race ... -run '^TestCareerRecall'`：7顶层PASS，0失败/跳过，9.291s。包括两个独立连接仅一次Consume、预算、原始SQL守卫、source/身份/隐私失效、空down/up与保留事实拒绝down、1秒真实DB时钟的selected UseUntil截止和过期批清理。历史TTL夹具与上述真实五分钟应用测试分别记录，不混称一项。
- Service/router/container `go test -race -p1 -count=1 -v ... -run '^TestCareerMemoryRecall'`：最终11顶层PASS（含新增本地janitor启停/错误重试测试），0失败/跳过；service3.375s/router2.465s/container3.418s。覆盖未知不重发、候选约束、250ms失效取消、caller断线后独立Fail、机器key403/no-store和默认关闭。
- 同范围repo/service/handler/router/container/client/types/interfaces vet通过，gofmt和diffcheck通过。新API binary真实构建通过。
- 前端52项相关测试（11项新增）全部通过；完整type-check通过；生产build通过，7084modules/34.43s，仅既有大chunk提示。之后只修正两条披露/清理文案，没有改变交互。
- native corpus CI触发路径补上166/167迁移，避免新预算/授权schema不触发原生回归。新PR准确head CI另核对，不用本机或父PR结果代替。

父Draft#36准确head d13a14ad8825b6aec1bdee1858dec5dd8b50db9e、merge8b71cf2e5d0abd3040b4b55b132ad994bfffd9e6的frontend run42073970821/backend run42073970990均成功。完整日志确认508前端测试、10主题测试、完整类型/构建49.40s；backend34包1570顶层PASS、0失败/跳过及verify_career完成。这不表示新167/召回代码已经在父PR CI中执行。

机器证据见[memory-recall-results.json](evidence/memory-recall-results.json)。仍未完成：召回候选进入模型的消费闭环、原生通用用途/期限、真实供应商/人工质量、Native/OV同条件评测、已生成父级摘要/缓存清理、完整故障/干净部署/备份恢复矩阵。完整十模块目标保持未完成。
