# 私有原文索引与检索 HTTP 契约

日期：2026-11-04。复用原生 pg_search 关键词、score 与原文引用验证；运行要求包含
迁移 159 的可见 heap 验证。完整 Knowledge Agent、资料类型扩展、向量/混合、模型问答、
真实质量与 OpenViking 继续待完成，不把本接口计为这些能力已交付。

## 配置和生命周期

`career_native_index.enabled: true` 或可信部署环境变量 `CAREER_NATIVE_INDEX_ENABLED=true`
启用发布/搜索；默认关闭，非法环境值关闭。还须实际 PostgreSQL UTF8、pg_search 0.25.11、
完整私有 schema/触发器和正在运行的维护循环。Capabilities 独立返回真实可用状态。

维护循环在 PostgreSQL 启动后注册到 ResourceCleaner，无论搜索开关是否关闭都继续
处理持久任务。SQLite/lite 不启动此维护循环。退出时取消并有界等待；单次 SQL 超时
不会把循环误报为已停止。工作进程退出时 capabilities 不再宣称可发布/搜索。

159 将旧语料置为待修复，用户只能在真实可见 heap 验证后检索。新来源写入、查询、
清理的 owner 锁与原始来源前后校验保持。[物理协议](NATIVE_PRIVATE_INDEX_MAINTENANCE.md)
说明旧快照、临时私有缓冲、事务回滚和备份边界。

## 路由

均位于 `/api/v1/career/knowledge`，要求当前活动 web user、tenant 和精确成员关系。
API-key 路由默认拒绝保持；管理员不获得其它用户来源权限。早期 private/no-store、
Pragma、Vary 和 nosniff 覆盖拒绝/错误请求；私人查询在 POST 正文，不写入 URL。

| 方法 / 路径 | 行为 |
|---|---|
| GET /capabilities | available/reason/keyword/vector/hybrid/question_answering；后三项当前 false |
| GET /sources?limit=20&offset=0 | 当前 owner 的授权历史元数据，稳定 created_at DESC,id DESC；limit 1..20、offset 0..10000 |
| GET /sources/:policy_id | owner 元数据及仍有效时的来源 basis；过期/撤销时 source=null、title='' |
| POST /sources | 明确授权并发布一个准确原文版本，201；不会采用客户端正文/哈希/owner/namespace |
| DELETE /sources/:policy_id?expected_generation=1 | 撤销检索授权，立即阻断；同一单向撤销丢失回执可安全重试，200 |
| POST /search | 准确选择、query、top_k，返回当前授权的原文引用；无命中为 [] |

发布正文：

```json
{"document_kind":"job","document_id":"<UUID>","version_id":"<UUID>","explicit_confirm":true,"idempotency_key":"<UUID>"}
```

文件简历和文件 JD 另需成功结果 `extraction_run_id`；手写 JD 禁止带 run。所有身份均
为 canonical 非零 UUID；request key 在 service 哈希。JSON 最大 64 KiB，拒绝未知 /
重复字段、不合法 UTF8 / surrogate、必填 null 和非对象；客户端不能设置生成/owner 字段。
policy 创建可能先于可重试的索引失败提交；固定来源唯一性与原请求键协调两步重放。
已撤销的旧键不能复活；重新授权需要重新核对来源并另给明确确认。

搜索正文：

```json
{"selections":[{"policy_id":"<UUID>","generation":1}],"query":"事务","top_k":5}
```

选择 1..20 个不同 policy，generation 必须 1；query 非空且最多 4096 UTF8 字节，top_k
1..20。owner/policy/generation/source/text hash/corpus 条件都在原生排序与 limit 之前。
返回 policy/generation、来源 basis、evidence 与原生 score；evidence 的 [start,end) 是
Unicode codepoint，包含准确原文 quote/hash、页/块/范围 locators 与 full/partial/unknown。
不返回内部数字 chunk ID、OID 或物理名字。元数据下推也可能参与 score，因此分数只
用于当前条件内排序，不直接跨选择/版本比较，也不是语义准确率或录用概率。

## 元数据与撤销

Source 包含 policy_id/generation/status/authority/index_state/source/title/chunk_count/
search_blocked/created_at。authority 为 authorized / expired / revoked。
过期授权只返回自己的 opaque 元数据，允许撤销后重新授权，不通过旧 basis 继续读原文。
index_state 区分 not_published / published / unavailable / cleanup_pending /
never_published / verified_online。现有 corpus 中有 pending purge 或 heap 修复时阻止搜索。

关闭搜索或原生引擎不可用时，来源读取和撤销仍走当前 owner 授权；不会因功能关闭
强迫保留检索许可。撤销只移除该检索授权，原始文件仍由原件管理处理。删除原件也
会原子撤销绑定、退休索引发布和持久排队；正常后台完成后才显示在线清理验证。

422 输入无效，409 代次/来源/容量变化，503 尚未启用、维护未运行或真实依赖不满足。
跨 owner 的有效 UUID 与不存在记录同为 404；401/403 不泄露私人原文。原始 SQL、
约束值、来源正文和查询文字不进入 HTTP 错误、panic 或普通 payload 日志。

## 页面

`/career/knowledge` 支持原件 / 版本 / 成功提取选择、完整原文预览、明确确认、未知发布
原请求重试、授权历史与分页、来源选择、原生搜索、空结果、重新授权来源验证后的
全文高亮、撤销确认 / 取消及清理状态。读取采用 latest-read/context guard，终端拒绝或
身份切换清除私人原文、引用和意图；不确定读取不使用旧 ready 状态继续检索。
引用按纯文本渲染，不执行 HTML/Markdown/远程媒体。

页面不保存私人查询到 localStorage；每五秒和窗口 focus 核对来源状态。来源失效或清理
状态变化会清除旧引用，不能用旧缓存补回。响应式与指定浏览器证据另记，不冒充全部
路由、完整无障碍矩阵、真实供应商或质量评测已完成。
