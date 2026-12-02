# Native 私有索引删除与重建执行器

日期：2026-11-04。依赖 157 的持久物理清理队列及 [发布/检索仓储](NATIVE_PRIVATE_INDEX_RUNTIME.md)。
迁移 158/159、维护仓储与可取消后台循环已接入 ResourceCleaner；[私有 API/页面](PRIVATE_KNOWLEDGE_HTTP.md) 默认关闭。
完整页面、进程/容器重启、向量/混合、问答/Agent、真实质量和部署验收继续待完成。

## 三类可验证结果

149 删除意向仍先进入 `pending`，立即通过 FK 移除在线片段。158 扩展状态为
`pending / never_published / verified_online`，新增 `career_native_index_purge_receipts`：

| 回执 method | 所需证据 | 意向最终状态 |
|---|---|---|
| never_published | tombstone 代次、binding/片段已无，且没有发布历史 | never_published |
| index_rebuilt | 原发布语料的新索引文件、准确 OID/代次、退休来源和已删片段 | verified_online |
| corpus_removed | 原发布语料对应 157 物理清理回执已验证，原 OID/名称实际不存在 | verified_online |

状态只能经对应回执推进，直接改成成功被数据库拒绝。回执不可改写；其父意向/租户
被删除时可级联清除。157 的物理清理队列无 tenant/policy FK，继续独立保留。
从未发布单独记录，不能显示成“已清理过实际索引”。

重建回执由 corpus `index_filenode` 真正改变后的数据库触发器生成，捕获 OLD/NEW 文件
身份。普通发布只增加 generation，不生成重建证明。157 BEFORE 触发器仍验证真实
pg_search 0.25.11、八列、分词器、分区与目录。直接插入伪造重建回执被拒绝。

## 已提交删除后的重建

后续完整回归发现：单独 REINDEX 仍可能保留最近删除元组的统计。本次实际失败中，
存活文档的 score 为 0.182321593，独立新索引为 0.287682116。PostgreSQL 的
[索引构建实现](https://doxygen.postgresql.org/heapam__handler_8c_source.html) 会顾及旧快照可能仍可见的最近删除元组。
159 因而将旧 corpus 全部置为待修复，搜索在验证前保持不可用。

新流程先将当前事务可见、绑定准确 owner 的存活片段放入 ON COMMIT DROP 临时表，
校验数量，再在 owner 锁内对**唯一已验证的用户子分区**执行 TRUNCATE ONLY / CONTINUE
IDENTITY / RESTRICT，原 ID、范围、哈希和创建时间全部回写后重建索引。没有 CASCADE、
没有重置共享序列，不触碰原件或普通 KB。数据库 guard 同时要求真实 heap 与 index
文件改变，单独 REINDEX 不能生成新成功回执或清除旧语料修复标记。

[PostgreSQL 17 的 MVCC 说明](https://www.postgresql.org/docs/17/mvcc-caveats.html) 明确描述 TRUNCATE 的快照边界。
应用私有访问与维护共用 owner 锁，避免同 owner 请求观察中间状态；无关旧快照则不会
让已删数据继续参与新索引统计。事务失败会恢复原堆、索引及证明，保持 pending。
相关并发锁和 100 MiB 容量下的延迟仍需完整部署压测，不能宣称无停顿。

`RebuildNext` 只从数据库挑选 pending 意向，不接受外部 owner 或任意来源参数。
拒绝 caller-bearing context 和 caller-owned SQL transaction，确保运行在删除提交后的
新事务中；嵌套 Gorm savepoint 不满足这个条件。它取已有 owner quota 锁，再复核意向
与原发布记录，锁定准确 corpus，执行原生 `REINDEX INDEX`，核对文件改变并更新代次。
回执及原意向状态随同一事务提交。失败/取消全部回滚，保持 pending 供重试。

旧 corpus 已退休时，等待其实际物理移除后记录 `corpus_removed`；不会用该 owner
后来创建的新 corpus 代替旧对象，也不会重建或删除新语料。尚无发布历史的任务
可以在普通 PostgreSQL 完成 `never_published`，不要求安装扩展。

搜索沿用 pending 门禁，直到准确回执完成才恢复；重建不会恢复已删 policy/binding。
失败记录固定 `cleanup_unavailable` 与 attempts；低 attempts 的任务优先，避免损坏的
旧语料一直挡住其它用户。等待旧 corpus 移除的任务不会挡住可处理的来源。

## 整个语料的物理移除

`ClaimCleanup` 用 `FOR UPDATE SKIP LOCKED` 领取 pending 或过期任务，持久化新 UUID
租约、递增 attempts 与一分钟有效期。领取与执行分别提交，丢失进程内对象不丢任务。
`CompleteCleanup` 只接受 opaque corpus ID/token，并重新读取数据库身份；用户无法指定
关系、索引名、OID、owner 或删除 SQL。过期/旧 token 返回未完成，不修改新任务。

执行时核对 registry 中旧 corpus/OID 已失效，原表/索引 OID、派生名称、固定父分区、
UUID bound 与索引归属。加表锁后再次检查；确认无残留行，再 `DROP TABLE ... RESTRICT`。
重命名、同名替换、其它关系或未知依赖均阻止删除；不使用 CASCADE。若原索引已经
移除，可以清理仍确认属于该 corpus 的空分区；同名替代索引受到保护。

完成更新仍绑定有效租约；157 数据库 guard 独立验证原 OID 与名称均不存在。
租约在 DDL 途中到期时，DROP 随事务回滚。错误释放回 pending；释放失败时保留租约，
到期后正常重领。错误只保存固定 identity_mismatch/cleanup_unavailable，不保存原文或 SQL。

## 后台循环与生命周期

`CareerNativeIndexMaintenance.Run` 是受调用方 context 管理的阻塞循环，没有 detached
goroutine。每轮同时尝试物理清理和来源重建，一条队列失败仍尝试另一条；错误至少
间隔两秒重试，成功/空轮按配置间隔（至少一秒）。调用方取消后有界退出；内部单次超时
不会误停整个循环。生产接线后，维护不应依赖检索开关或当前用户仍然有权限。

重建是纯数据库事务，不需要在事务外模拟额外租约；物理清理使用 157 持久租约。
无模型、网络投影或 Redis 外部副作用，本增量不授权这些后续任务。
Discard logger 与固定安全错误继续适用于所有维护 SQL。

## 直接验证与范围

- 本地 pg_search 0.25.11，应用发布→已提交来源删除→维护重建→恢复授权检索；原生
  score 与独立新建索引在相同完整 owner/source/hash 条件下相等，已删 canary 不返回。
  原生元数据条件也会影响 score，不能拿仅查正文的分数当同条件对照。
- 两个真实连接并发领取同一任务仅一个成功；租约过期重领、迟到 token、同名替换、
  RESTRICT 依赖阻挡、DDL 途中租约到期回滚、失败后重试均通过实际数据库验证。
- 实际租户硬删除后物理队列保留；重建回执随源意向级联删除，独立物理任务仍在。
  同一 owner 新建语料继续可检索，旧任务不改变其文件或记录。
- 失败回执触发器使实际 REINDEX 回滚，旧文件/代次保持；重建仓储并使用新连接后
  能从持久任务继续。这里验证的是进程内状态丢失，不等于真实进程/容器重启通过。
- 普通 PG 通过实际 golang-migrate whole-file driver 验证 158 UP/DOWN、未知依赖失败
  后触发器恢复、从未发布与禁止假成功。完整运行库内事务验证 157/158 UP/DOWN 并
  ROLLBACK，最终仍 `156 / dirty=false`，没有持久修改运行库。
- 后台循环的重试、取消与 caller 拒绝为受控仓储单测；实际 DDL/租约/回执为原生
  数据库测试。完整 HTTP→后台进程、重启恢复与浏览器接线仍待验收。

本地回归命令（独立合成 DSN 由环境提供，密码不写入命令）：

```sh
go test -p 1 -tags career_native_index -count=1 -json \
  ./internal/application/repository ./internal/application/repository/retriever/postgres \
  ./internal/application/service -run '^TestCareer(NativeIndex|NativePrivate|OwnerIndexNative|JobFiles)'
go vet -p 1 -tags career_native_index ./internal/application/repository \
  ./internal/application/repository/retriever/postgres ./internal/application/service \
  ./internal/infrastructure/careerstructure ./internal/types ./internal/types/interfaces
```

原生 CI 将 26 个必需顶层用例设为零跳过门禁。本地与准确提交的远端结果分别核对。
验证指在线索引与目录状态，不承诺擦除备份、WAL、已下载副本或全部底层磁盘字节。
158 DOWN 遇到任何成功回执或已重试任务会拒绝，保留验证事实供显式迁移。

后续 CI 核对：`7dd34d7ab` 的 native 41844496022 通过，backend 41844495926 失败。
日志显示旧 HTTP 集成夹具的连接更换后丢失 session search_path，后续查询找不到表。
修复将 namespace 放进每个连接的启动 DSN，新增真实 PostgreSQL 强制换连接检查，
本地通过。修复提交的完整远端复验单独核对，保留原失败记录，不宣称旧检查全通过。
