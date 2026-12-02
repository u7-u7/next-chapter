# Career API v0.7 — 私有文本向量发布

2026-11-05 增量。沿用 `/api/v1`、真实 web user、当前工作空间与 Career 私有响应
头/错误/日志边界。本文不升级旧模块能力声明，也不表示向量查询、混合查询、问答、
Agent、真实供应商或完整知识页已验收；原 knowledge capabilities 的对应字段仍 false。

## 部署与密钥

新增独立配置，默认关闭，不从模型列表或关键词开关自动启用：

```yaml
career_embedding:
  enabled: false
  allowed_model_ids: []
  timeout_seconds: 30
```

允许列表最多 64 个 ID，采用既有严格 Unicode/控制字符校验、去重与复制语义。
timeout 为 1–30 秒。这里只允许服务器管理的实际原生 Embedding 模型；不接受用户
提供 URL、provider、维度、原文、向量或 owner。支持矩阵沿用
[冻结传输](PRIVATE_EMBEDDING_TRANSPORT.md)：固定 HTTPS 的 OpenAI-compatible 文本协议，
开发 loopback HTTP 仍需原生 SSRF 白名单，拒绝签名/多模态/自定义 header/静默截断。

个人密钥接口 `GET/PUT /career/model-credentials` 复用 161 的加密、AAD、CAS、
blocked 与明确 deployment 模式。target 新增 `model_type: KnowledgeQA | Embedding`；
两类允许列表分别检查，不能把对话允许 ID 当作向量许可。GET 仍不回显密钥、密文、
尾号或密钥摘要，存取配置不调用模型。默认对话模型选择仍只列对话用途。

## 接口

所有路径以下列前缀开始：`/api/v1/career/knowledge/embedding`。

| 方法与路径 | 行为 |
|---|---|
| GET `/capabilities` | `available/reason/models`；models 为 `id/provider/model_name/destination/dimensions/batch_size`。ready 只代表已配置的本地链路，不证明提供方连通或质量 |
| POST `/intents` | 严格完整 JSON `{policy_id,generation,model_id,offset}`，上限 8 KiB。创建原文批次预览，不发模型 |
| GET `/intents/:intent_id` | 重新核验当前来源/身份，重建预览与 consumed/run_id 状态，供未知结果核对 |
| POST `/intents/:intent_id/confirm` | 严格完整 JSON `{approved:true,idempotency_key:UUID}`，上限 8 KiB；确认、预算准入后最多发送一次，再记录结果 |
| GET `/runs/:run_id` | 重建当前授权并返回持久回执；过期在途状态转 unknown，不重发 |

模型选择仍须当前租户/主体/成员关系有效。来源只允许自己的 active generation=1
policy，对应确切版本/提取/哈希与创建时成员快照。管理员、机器 key、客户端 owner、
同租户其他用户、已删来源与旧成员快照没有私有读取或发送特权。

### 原文预览

来源按既有 512 rune、64 overlap 原文范围生成片段，只跳过完全空白片段；不会
trim、改写、重新编号原文范围。offset 是有效片段序号，须为当前模型 batch_size
的整数倍。每批最多 20 个，仍服从模型更小批次/输入限制。相同来源、模型空间和
批次已有向量或仍在发送时，返回 409；不暗中覆盖或重复付费。

预览含 `id/policy_id/generation/model_id/offset/provider/model_name/destination/
dimensions/total_chunks/source/exact_payload/created_at/expires_at/consumed/run_id/
prior_delivery_may_have_occurred`。exact_payload 是 `{start,end,text}[]`，披露逐字文本
及引用位置；实际 embedding input 只发这些 text，owner 和原文位置不上传。
模型、维度和原生 wire 设置固定在快照中。目的地是固定接收方 origin，完整最终 URL
在内部冻结，不会在发送时重跑路由 hook。预览有效 5 分钟，以数据库时钟为准。

预览与实际发送分别核对个人凭据的冻结绑定/修订。若在模型读取后、数据库发送准入
前轮换密钥，事务拒绝，不记账、不发旧密钥。数据库 run guard 也核对当前凭据修订。
保存允许发送偏好或密钥，均不能代替本次 approved。

### 请求预算与回执

每批一个真实 HTTP 请求，共用持久个人偏好与 UTC 日请求额度。确认在同一 owner /
来源事务内消费 intent、创建 `embedding` reservation 和 sending run，随后事务外调用
原生私有客户端。不拆批、不 pool、不隐式重试、不跟随重定向；还关闭 Go HTTP
transport 在复用连接和 idempotency header 下的隐藏 POST replay。

回执为 `id/intent_id/status/error_code/delivery_may_have_occurred/indexed_chunks/
total_chunks/source_complete`。status 为 sending / succeeded / unknown；source_complete
表示该来源与模型空间全部有效片段已有向量，不能当作该次旧运行成功的替代。

发送后超时、取消、提供方失败、写入回执不明、配置变化均保守保留可能投递与预算。
原意向再次 confirm 只读已有回执。unknown 后需要新预览和明确确认才能新发，预览
会提示此前可能投递；新请求独立占预算。发送超过 90 秒仍未终结，读取回执会标记
expired/unknown，绝不由重启或轮询自动重发。

返回前再次核验来源/成员、模型快照及当前个人凭据/发送偏好。向量数量、顺序、
维度、有限值、非零范数和原文范围均需通过。只有完整一批提交后才返回 succeeded；
不保存半批。上游 body、URL/解码错误和向量不出现在 API 错误或日志中。

## 存储、撤销与恢复

162 新建独立 intent/run 元数据。只有已有 `public.vector` 扩展和 `career_private`
命名空间时，创建真正的 `career_private.embedding_vectors` pgvector 列；迁移不安装
扩展。普通 PostgreSQL 保留元数据迁移能力，但发布服务不可用，无 array、内存或
共享 KB 回退。开发/CI 初始化扩展与生产迁移分别处理。

向量绑定 tenant/subject、policy/generation、冻结模型空间、来源原文位置与片段哈希，
且通过 FK 绑定不可变来源和已消费意向。来源删除/撤销级联清除意向、运行和向量；
成员、用户或租户快照失效也独立清除这批派生数据。原 BM25 语料的 invalidation
不能代替向量生命周期。预算事实独立保留，来源删除不退款。

每 owner 最多 1,000 个保留意向；仅过期未消费预览可回收。向量容量沿用 50,000
片段上限，正在发送的批次也预占容量，避免并发超卖。向量不引用可重建 BM25 heap
的物理 row ID，原 heap 重建无需放宽或移除向量 FK。现有 purge receipt 的
`never_published` 仍只描述 BM25，不作为向量从未生成的证明。在线行集清除不代表
备份、WAL、下载副本或提供方保留已擦除。

离线恢复工具对 162+ 增加 embedding live intent / sending run 的安静检查；161 可信
归档继续原规则。它仍不支持繁忙工作流恢复。162 DOWN 遇到意向、运行、向量或
embedding 预算事实拒绝回滚，不能删除事实来伪造未发送。

## 验证与尚未验收

本轮直接验证使用合成来源、实际 PostgreSQL/pgvector、真实本机受控 HTTP、生产
handler/service/repository/原生模型客户端。HTTP 身份为受控 typed context，不能
称真实 JWT 登录浏览器发送验收。完整命令/结果见验收台账本轮记录。

新标签截图只验证当前 Vite 设置页的只读说明（连接现有 161 API、无允许模型、无
设置写入或供应商调用），不冒充新 API、embedding 下拉项或发送页面验收：
![设置页用途说明](evidence/2026-11-05/embedding-credential-purpose.jpg)

仍需完成：知识页预览/确认/进度/历史界面、query embedding 的独立同意、精确向量
与混合排名、引用问答/Agent、实际进程/容器重启恢复、规模/成本及真实百炼质量。
未调用付费供应商，未使用旧公开密钥，未将受控向量当作真实语义质量分。

后续 163 已实现 query 独立同意、精确向量/混合检索及真实登录知识页，见
[API v0.8](API_CONTRACT_V0_8.md)。上文是 162 原增量范围；不据此回写其历史验证。
