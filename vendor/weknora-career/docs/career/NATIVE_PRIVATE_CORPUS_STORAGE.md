# 私有语料存储与原生验证

状态：157 存储/生命周期迁移和原生探针已在本地验证。应用发布、检索、后台执行器
和私有 HTTP/UI 尚未接入；旧 unavailable gate 保留。以下不等于可用 RAG/Agent。

## 物理隔离与注册

`career_native_index_corpora` 以 tenant + typed web_user 唯一归属，保存 opaque UUID、
原生方言版本、关系/index OID、文件身份与代次。关系名只由 UUID 派生，不接受客户端
namespace。注册触发器检查真实 BM25 index、固定父表、UUID 单值分区边界与有效目录
身份；普通表、错误分区、不完整字段/分词配置与跨 owner 数据不可冒充独立语料。

`career_private.corpus_chunks` 使用 PostgreSQL LIST 分区。每个用户的子分区和 BM25
索引物理独立；不在普通 KB/embeddings/chunks 中写入私有材料，也不在旧共享
`career_private.source_chunks` 上建立索引。157 拒绝迁移非空的旧片段表。

片段内容不可 UPDATE；即使重算长度与摘要也不能替换原文。片段 FK 同时绑定 corpus owner、policy generation、原件/文本哈希；SQL 校验 Unicode
范围长度和片段 SHA-256。`career_native_index_publications` 保留不可变来源、数量、
格式版本与发布代次。`retired_at` 仅表示来源/语料已失效，不能当作索引 purge 成功。

149 的 `WithAuthorizedSources` 继续只授权 SEARCH 回调。157 没有将它变成发布权限；
后续发布需要专用操作，从当前授权原件重建并复核内容，不能接收客户端构造的 view、
片段、哈希或 owner。154 已扩展底层绑定以支持文件 JD，本轮存储样例主要使用手动 JD。应用发布/引用
仍需验证 PDF/DOCX 与文件 JD；技术资料等完整来源支持也继续保留，未从目标移除。
本语料服务原始证据域，不把成长记忆或面试会话伪装为 JD 接入。

## 删除与持久清理

源 binding 删除原子移除片段并使发布来源 retired；149 purge 意向仍是 pending，
不会从 FK 行数为零推断物理索引清理完成。成员 ID/身份/状态/更新时间、用户快照
失效、租户停用或删除会移除对应语料注册和在线片段，创建独立清理任务。

`career_native_index_cleanup` 没有 tenant/policy 级联 FK。原行删除后，任务仍保留
opaque owner hash、对象身份与代次，包含待处理、租约运行和 verified_online 状态。
身份字段不可变，未过期租约不能被抢占；完成仅在原表/index OID 和固定名称均不存在
时允许。改名、仅删行或清除旧 outbox 不能冒充删除；完成记录不能重新开启或普通删除。
下迁移拒绝非空来源/清理记录或残余分区，未知依赖导致整个下迁移回滚。

这些是存储约束。真正的租约领取、重试、目录身份校验、DROP/REINDEX、完成回执、
跨进程恢复仍需应用执行器实现与验证。任务中的 owner hash 是假名标识，未宣称它
不可关联；备份、WAL、下载副本和物理安全擦除仍是独立保留面。

## 实际原生探针

固定 pg_search 0.25.11，不创建替代 operator/score，也没有 ILIKE fallback。

| 观察 | 实测结果 |
|---|---|
| 独立 A 索引，B 加入 1,000 条短文 | A 两个结果分数/顺序完全一致 |
| 共享索引，SQL 在排序/limit 前过滤 A | A 顺序由 1,2 变成 2,1；owner 过滤不足以隔离统计 |
| LIST 子分区上的真实 BM25 | 可独立索引和检索 |
| 提交删除后重建 | 已删 canary 不返回，新文件身份不同，剩余分数与独立新建参考索引一致 |
| chinese_lindera | 实际命中中文“项目”条目 |

同一删除事务内重建曾保留旧语料统计，未作为成功证据；实际回归要求先提交删除，
再从新事务重建并和独立参考比较。这里是合成引擎/存储回归，不是人类质量评测。

## 运行与 CI

使用明确命名的独立合成数据库（名称以 `career_` 开头），已安装真实 pg_search
0.25.11。将凭据留在私有环境中；DSN 可省略密码并由 `PGPASSWORD` 提供。

```sh
export CAREER_TEST_POSTGRES_DSN="$CAREER_NATIVE_INDEX_TEST_POSTGRES_DSN"
go test -p 1 -tags career_native_index -count=1 -v \
  ./internal/application/repository \
  ./internal/application/repository/retriever/postgres \
  -run '^TestCareer(NativeIndexStorage|OwnerIndexNative)'
```

原生集成用例显式 build tag，并在缺 DSN 时失败。普通 PostgreSQL CI 仍运行不带
扩展的空迁移/回滚用例；独立 native CI 提供真实 ParadeDB，并断言所有必需用例通过、
零跳过/失败。只在随机测试 schema 和一次性私有命名空间中保存合成文本，不替换现有
部署命名空间。当前本地 7 个顶层、6 个子场景及同范围 vet 通过；远端结果单独核对。

完整索引字段曾因 BPCHAR 类型失败；保留哈希的精确 64 个十六进制字符格式和来源 FK，改用
原生引擎支持的 TEXT。真实 `|||` operator 在本版本的 pg_catalog，按扩展成员目录
解析；旧 scaffold 的 namespace allowlist 不含它，不能仅移除统计 gate 就开放应用。
已实际执行 owner/policy/generation/hash 全部过滤、多选来源 OR、排序前 limit，
包含更高分但未选择的来源；错误 owner/hash 的实际 RowsAffected 为 0。

首次元数据夹具部分扫描覆盖了预先赋值的 UUID，实际测试失败；已分开目录查询结果
和身份输入。成员触发器按真实授权快照字段工作，兼容没有 role 列的旧测试形态；
role 不构成私有数据归属授权。复验未放宽 owner、hash、目录或物理删除断言。
每次查询使用新的结果容器并核对行数，避免 ORM 无行扫描保留上一查询的结果。

普通 PG 用例还通过和生产相同的 golang-migrate PostgreSQL whole-file driver 路径
验证空 UP/DOWN 和失败 DOWN 的原子回滚；完整文件执行，不能切为独立语句。
本机完整运行库另在事务内执行 UP/身份触发/DOWN 后回滚；该库仍为版本 156，
未将存储验证算作实际部署、后台恢复或 RAG 开放。

技术依据：[PostgreSQL 17 分区](https://www.postgresql.org/docs/17/ddl-partitioning.html)、
[REINDEX](https://www.postgresql.org/docs/17/sql-reindex.html)、
[固定 ParadeDB 源码文档](https://github.com/paradedb/paradedb/blob/e66d6b01be8054694d18b1132d8300223f379ac4/docs/documentation/indexing/create-index.mdx)。
