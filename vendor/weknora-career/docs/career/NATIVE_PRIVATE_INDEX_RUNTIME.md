# Native 私有索引发布与检索仓储

日期：2026-11-04。依赖 [157 存储](NATIVE_PRIVATE_CORPUS_STORAGE.md)。本仓储已接入
[私有 HTTP、服务容器与页面](PRIVATE_KNOWLEDGE_HTTP.md)，默认关闭；旧共享 unavailable gate 保留。
不将关键词检索写成向量/混合检索、模型答案、Knowledge Agent 或完整产品完成。

## 内部调用契约

`CareerNativeIndexRepository.Publish(ctx, {PolicyID, Generation, ExplicitConfirm})`
只接受确切 policy、generation=1 和显式确认。owner、原件/提取输出、哈希、片段、
corpus UUID、关系名和索引身份均由仓储推导，客户端没有 namespace/DDL 输入。
使用专用发布事务，不通过只允许 SEARCH 的 `WithAuthorizedSources` 回调写入。

调用前后均核对当前活动用户、租户、准确成员快照、policy/binding 和不可变来源。
每次操作使用原文，不使用人工改写的 claims。512 个 Unicode codepoint 一段，
相邻重叠 64，保留 CRLF、组合字符、emoji 和全部原始空白，计算准确片段哈希。
空文本为零片段；缺少证据不自动补写内容。

一个 owner 对应一个 LIST 子分区与真实 BM25 索引，固定 chinese_lindera。注册与
每次重放检查真实 OID、文件、分区边界、pg_search 0.25.11 扩展归属、完整八列、
tokenizer 与索引有效性。新分区/索引、正文和回执同事务提交，任一步失败全部回滚。
发布回执记录来源与格式，不输出物理身份。重试逐片核对已存原文，不再插入或升级
代次；其它来源发布带来的较新 corpus generation 不会错误阻止原回执重放。
退休回执、缺失/更改片段、失效权限和目录身份漂移均拒绝，不自动修复或复活。

`Search(ctx, {Selections, Query, TopK})` 使用原有 SEARCH 授权事务，在排序/limit 前
绑定 owner、确切选中来源、generation、source/text SHA 与 corpus。查询文字始终参数
绑定，关系名只从已验证 UUID 推导。复用原生 score 兼容解析、扩展归属验证、关键词
表达式和结果原文重建；不使用 ILIKE、共享用户索引或跨用户统计。

返回 policy/generation、完整来源 basis、原文 evidence 与关键词 score。内部 chunk
数值 ID、OID、SQL 名称不作为对外引用。引用复用 `careerstructure.LocateEvidence`
的 PDF 页/区域、DOCX block、手写 JD 范围验证；历史 v1 parser 的 Partial 标记继续
保留，unknown/partial 不升级成 full。文本只作为不可信纯文本。
返回前再次核验所有选中来源；事务失败或取消即丢弃整批结果。无命中返回空数组。

159 起额外检查持久 heap 验证状态。历史语料先进入修复队列；仅换 index 文件不足以
恢复搜索，需从当前可见片段重建 heap 后验证。详见 [旧快照与统计清理](NATIVE_PRIVATE_INDEX_MAINTENANCE.md)。
原生条件下推也可能将元数据条件计入 score；分数用于当前查询/选择/语料内排序，
不直接跨来源选择或语料版本比较，更不表示语义准确率或录用概率。

## 容量、删除与错误

- 单来源最多 1 MiB，沿用当前私有提取和结构审阅文本上限，超限整体拒绝。
  一个 corpus 最多 50,000 片段、100 MiB 原文片段字节（包含重叠）；最多 1,000 个
  活跃或尚未移除的物理 corpus。配额统计在 owner/分配锁内，不承诺无限规模。
- 发布总超时 30 秒，事务内单语句 25 秒、锁等待 5 秒。搜索沿用 5 秒授权总超时，
  单语句 4 秒、锁等待 1 秒。真实连接取消可中断等待；上下文取消后不返回旧结果。
- 来源删除已由 FK 立即移除行并退休回执。只要同 corpus 的已发布来源还有 pending
  purge，搜索返回 unavailable，避免已删内容继续影响索引统计。这里没有伪造 purge
  完成；158 的 [维护执行器](NATIVE_PRIVATE_INDEX_MAINTENANCE.md) 生成准确回执后才能恢复。
- 用户/成员/租户失效使 corpus 立即失效，157 非级联物理清理任务继续保留。
  物理移除/租约重试已实现并局部实测，生产接线与真实重启恢复仍待完成，故本仓储尚未对生产用户开放。
- 私有事务与 SQL adapter 使用 Discard logger，错误只保留固定授权/冲突/容量/取消
  和 unavailable 语义，不输出数据库约束值、私有查询、原文或物理关系名。

## 实际验证与未测范围

本地真实 pg_search 0.25.11 与隔离测试数据库执行应用发布/检索，而非只直接 SQL
插入探针。覆盖 Unicode、重试与跨来源代次、并发重试、同/跨租户拒绝、成员撤权、
事务失败回滚、写入后最终权限失败、目录改名与片段缺失、实际锁等待取消、容量、
选中来源排序前过滤、跨 owner 分数稳定、无命中、源删后禁用与 pending 状态。
原生文件 locator 测试使用已持久化的合成提取夹具，不冒充本轮重新运行真实 PDF/
DOCX parser；resume、文件 PDF/DOCX JD 三条来源链均走实际 policy/仓储/native SQL。

命令（先以环境变量提供独立合成数据库 DSN，密码不写入命令或文档）：

```sh
go test -p 1 -tags career_native_index -count=1 -json \
  ./internal/application/repository ./internal/application/repository/retriever/postgres \
  -run '^TestCareer(NativeIndex|NativePrivate|OwnerIndexNative|JobFiles)'
go vet -p 1 -tags career_native_index ./internal/application/repository \
  ./internal/application/repository/retriever/postgres \
  ./internal/infrastructure/careerstructure ./internal/types ./internal/types/interfaces
go test -p 1 ./internal/application/repository/retriever/postgres \
  ./internal/infrastructure/careerstructure ./internal/types
```

最终结果与准确远端提交/CI 在 PR 中分别记录。执行器生产接线、HTTP/页面、重启恢复、
向量/混合、真实模型引用问答、Agent、OpenViking、人工质量与完整部署继续待完成。
