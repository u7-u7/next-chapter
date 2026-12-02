# 私有引用回答：领域校验与原生传输

日期：2026-11-05；本文记录 #20 的传输增量状态。后续164与生产API见
[API v0.9](API_CONTRACT_V0_9.md)，不能将下述历史未接线说明当成当前API状态。
父增量为 #19 的私有混合检索。落实已批准设计的问答边界，
**不是完整 Knowledge Agent、生产问答接口或语义质量已完成的声明**。
`question_answering` 继续 false，没有新 HTTP 路由、配置开关、迁移或自动模型调用。

## 输入与引用

`internal/infrastructure/careeranswer` 从可信检索结果构建不可变 Prepared：
一个最多1000 rune 的问题、最多10个完整原文片段（每个最多512 rune）。
片段绑定 policy/generation、source/version/extraction、原文/片段 SHA256、来源种类
和绝对 Unicode code-point `[start,end)`。相同 policy 的元数据不一致、重复范围、
无效哈希/原文长度/版本/非有限分数均拒绝，不静默截断或替换候选。

模型只收到 schema version、问题、临时 `c1…c10`、kind/start/end/text；完整服务器
provenance 不发给模型。EvidenceDigest 单独绑定全部私有来源元数据，即便两份版本
有完全相同的片段，也不能共用旧发送意向。临时候选 ID 不提供任何读取权限。

模型输出固定 JSON `status,claims`。`answered` 至少一条、至多8条，每条1..1000 rune，
各含1..5个引用：candidate_id、绝对 start/end 和逐字 quote。每个引用须完全在其本次
候选片段内，按 rune 重建，不翻译/归一化/纠错。`insufficient_evidence` 的 claims
必须为空；无候选时直接本地 NoEvidence，不能建立有效发送 permit。

严格拒绝缺失/null/未知/大小写别名/重复或转义后重复字段、浮点/越界范围、无引用
断言、伪造候选、重复引用、尾随 JSON、Markdown fence、坏 UTF-8/孤立 surrogate、
超过32KiB输出。`careerjson` 统一既有面试/路线的编码、重复键、深度和尾随校验，
原领域错误与必需字段/业务规则保持各自边界，没有通过 JSON 修复生成成功答案。

**逐字存在不等于语义支持。** 当前 parser 不声称能自动证明引用支持回答，也不验证
原资料真实性。自由回答保留为模型建议；最终页面和人工标注评测仍须检查相关性、
否定/条件是否保留、每条断言有无支持。不能用上述结构测试冒充模型准确率。

## 发送与原生复用

`internal/application/careeranswermodel` 复用 careermodelsnapshot 与原生四种文本协议：
OpenAI Chat Completions、Responses、Anthropic Messages、Google generateContent。
默认 Config 关闭，显式模型 allowlist；仅接受当前 web_user/tenant，拒绝 machine key
和 execution-tenant 变化。Select 只生成接收方/模型披露，不发送任何原文。

BuildDisclosure 包含完整 system/user 消息；user JSON 后的固定 schema 提示也在披露中。
Chat 的 Format 为 nil，避免原生适配器再次附加未披露后缀。静态 ProtocolDigest
绑定提示、wire version、schema、temperature=0、4096 max tokens、cache retention none；
另有精确 PayloadDigest、完整 EvidenceDigest 和已含个人密钥修订的 ModelDigest。

TrustedPermit 是内部受信构造器，**不代替持久准入**。未来仓储必须先按当前主体原子
核对会员、来源、偏好、密钥修订、独立问答同意与预算，再交付服务器 UUID intent/run/
lease、截止时间和四个 digest。不可缺少的 ContinueSend fence 在实际 Chat 前和通过
解析后分别重查；复制/并发 permit 共用一个 atomic，最多发送一次。即使 fence 或
提供方失败，已消费 permit 也不能重用。

冻结客户端只使用获准快照，不调用可变 GetChatModel 或隐式租户云凭据 fallback。
返回前重新冻结核对当前模型/密钥修订并执行第二次 fence。受限30秒/持久 deadline，
取消/超时/非法输出/工具请求/长度截断/撤权/模型变化都无成功结果；不保留上游错误
正文，不重试、不切协议、不解析图片、不执行工具。Result 默认 JSON 与日志输出
脱敏，只允许复制已验证原始 JSON，供下一层独立重验。

## 未完成的生产链

在 #20 快照中，适配器尚未注册到 DI，也没有队列/数据库发送意向或产品入口。现有 query embedding
同意不能授权聊天发送；没有把可伪造的回调冒充真实数据库准入。持久问答仓储仍需：

- 独立完整披露/一次确认/当前偏好及预算，执行状态与不确定发送不可重放。
- 精确来源依赖及成员快照；删除/撤销、过期、凭据轮换、迟到结果与重启不复活。
- 每次结果读取重新核对 ACL；子引用重新调用原文定位，不照搬整段 locators。
- 个人检索工具/Knowledge Agent 与知识页确认、进度、问答、历史和引用 UI。
- 真实安全换新模型、人工支持性标注、Native/OV 同条件与规模/成本/容器验收。

## 本地直接验证

Go1.26.0；不需要真实资料或供应商凭据，HTTP RoundTripper 完全在内存中响应，
没有本机/外部 socket 拨号。这是实际原生 request builder/client 的协议测试，
不是供应商语义测试、真实授权仓储、JWT、浏览器或部署验收。

以下7包 `go test -p 1 -count=1 -json` 与 `go test -p 1 -race -count=1 -json`：

```
./internal/infrastructure/careerjson
./internal/infrastructure/careeranswer
./internal/application/careeranswermodel
./internal/infrastructure/careerinterview
./internal/application/careerroadmapmodel
./internal/application/careerinterviewmodel
./internal/application/careercompositionmodel
```

各64顶层/231含子场景、7包通过，所有层级零失败/跳过。新3包16顶层/101含子场景。
同7包 `go vet -p 1`、许可证 bundle、gofmt、git diff --check 通过。生产 CI 脚本新增
3包，不只跑本地特选测试。前端/数据库未修改，本增量未重跑十五路由或完整应用构建。

覆盖 Unicode emoji/组合字符、逐条引用、拒绝非法 JSON/来源/范围/容量、零证据、
来源深拷贝/版本摘要、20个并发 permit、前/后 fence、配置及个人密钥修订变化、
取消/超时/提供方错误/非法输出、固定披露与原生 HTTP 四协议的完整消息等值。
另验证提供方503只发1次、原生目录 A→B→A 不改变已经冻结的接收方/认证/协议，
日志不含本次问题/原文/输出/合成密钥或上游错误。最初两次失败来自测试夹具的错误
API-key context 类型及替换模型后旧 fence 比较，修正夹具后上面的最终检查通过。
