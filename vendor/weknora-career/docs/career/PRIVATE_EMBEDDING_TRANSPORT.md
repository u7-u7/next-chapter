# 私有文本 embedding 传输

2026-11-05：完整私有向量链的传输增量，非生产向量发布或检索能力。
完整范围见 [实施细化](../plans/2026-11-05-private-vector-design.md)。

## 实现边界

`embedding.FreezePrivateText` 深拷贝模型行和原生目录解析结果，绑定模型、维度、
协议、完整请求 URL、原生 wire 设置与个人凭据修订。百炼的原生 endpoint hook
在冻结时只求值一次，发送不再重跑；跨接收方路由、URL 查询凭据、签名鉴权、
自定义 headers、本地模型发现和静默截断均拒绝。调用方传来的模型行必须来自
已经完成用户/租户授权的可信服务，快照本身不提供数据库读取授权。

首批支持固定 HTTPS 的 OpenAI-compatible 文本 embedding，包括百炼
`text-embedding-v4`。受控开发回归允许 literal loopback HTTP，同时仍要求原生
SSRF 白名单；普通外部 HTTP 不允许。此支持矩阵不包含多模态或通用图像向量。

`PrivateTextClient` 不是普通 `Embedder`：不暴露图片、pool、可变配置或缓存，
也不经过普通 embedding 的 Langfuse/debug 装饰器。它要求可信私有调用标记和
与构建时一致的 typed web_user/tenant；标记不等于逐次发送授权，也不证明用户或
成员当前有效。来源、当前成员、偏好、同意和预算仍必须由后续应用层持久事务核验。

一次调用最多 20 文本（还受原生供应商更小的批次上限约束）、每项最多 8192
Unicode 字符（同样受目录更小限制）、总文本不超过 128 KiB；query 恰为一项。
整批校验后只发送一个 HTTP 请求，不拆批、不自动重试、不跟随重定向，不回退
到普通模型工厂、另一接收方或部署默认密钥。网络超时/断连的结果未知，不能据此
退还预算或重发。请求受上下文取消和最长 90 秒期限限制。

复用原生协议的返回 index 排序，但私有调用拒绝缺失 index 的位置猜测。向量
数量、维度、有限值与非零范数必须完整通过。上游 body、URL、解码错误与嵌套
错误链不会传到调用方；取消/期限错误保留静态 context 语义。

普通未标记调用保留原生批次、重试、图片、日志及 positional-response 兼容。
普通 embedding 工厂拒绝私有标记，Ollama 在发现/推理前拒绝。debug/Langfuse
即使误包装私有上下文也不输出正文或向量。

## 本轮证据

- 两个影响包的实际受控 HTTP 与 `-race` 回归：219 个含子场景通过，零失败/跳过；
  57 个顶层，包含 11 个私有传输顶层测试。显式不运行需要操作员指定真实端点/数据的 `TestLive*`。
- 百炼原生路由、1024 维请求/响应、中文、doc/query 参数、乱序 index 重排；
  披露后模型/目录/endpoint closure 变化不改变已冻结请求。
- 不同主体/租户、无私有标记、无效 UTF-8、批次/字符容量、配置拒绝、取消、
  错误 body/维度/重复或缺失 index/非有限或零向量、断连与 307 重定向。
- 真实启用 Langfuse collector 与进程级 debug 文件后，私有请求无导出/正文日志；
  同设置的普通调用正对照仍有导出/日志。
- 本机 `verify_career.sh` 的 domain 阶段，旧解析器两项 HTTP 测试失败：Darwin
  `resource.setrlimit(RLIMIT_AS, 2 GiB)` 抛出 `ValueError`，不修改或放宽该限制来
  通过检查。其余 domain 包通过；完整脚本的 application/vet/Python 后续阶段
  因前阶段失败未执行，单独检查与 Linux CI 结果另记，不能称完整脚本通过。
- 七个 application 包另行检查：392 个顶层通过，699 个含子场景通过，零失败；
  一项 native Python/HTTP 集成因未设置该独立命令的解释器而跳过，仍待 Linux CI。
  九个影响包的 `go vet -p 1` 通过。

## 未完成范围

PR #17 的传输增量尚未接入 credential 编辑器的 embedding allowlist、持久发送意向/预算、
异步批次执行、pgvector 存储/删除验证、向量/混合查询、知识页 UI、问答或 Agent。
知识页 `vector/hybrid/question_answering` 继续为 false。未调用真实百炼，未使用
此前公开过的密钥，未形成真实语义质量或成本数据。下一步按完整计划接入这些
应用链路，不把受控传输测试当作向量能力或真实供应商验收。

后续 162 已实现独立允许列表、个人凭据、发送意向/预算与实际 pgvector 批次发布，
详见 [v0.7 增量契约](API_CONTRACT_V0_7.md)。查询/混合、界面、真实供应商和完整
质量范围仍未完成；上面的 PR #17 历史测试记录不改作后续增量的通过证据。
