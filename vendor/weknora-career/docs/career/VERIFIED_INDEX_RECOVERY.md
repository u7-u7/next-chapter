# 可信归档后的私有索引离线恢复

日期：2026-11-05。范围：**独立、离线、安静状态的逻辑恢复副本**。普通检索的物理身份、
来源授权、精确成员、引用与删除检查不改变。本工具不提供 Web/admin 接口，不在应用
启动时自动按名字接管对象；繁忙工作流、未完清理、活跃同意或已开启模型发送会被拒绝。
这些状态的恢复、源实例切换/停机、备份之后的删除日志和模型未知投递边界仍须另行完成。

## 信任与预检

`scripts/career_index_recover.py` 接受备份目录、专用恢复容器、已知归档 SHA-256、已知
manifest SHA-256 和新 audit 路径。两个校验值必须来自可信备份过程并安全转移；校验
值不是签名，不能为未知来源的 SQL 归档提供真实性担保。snapshot 现在另存
checksums.json，主密钥仍不进入归档或清单。

目标须是 `weknora-career-restore-*` 并带相同 `weknora.career.recovery` 标签；集群身份
必须与原备份不同。备份/日志目录拒绝源码/Git 工作树、symlink、宽权限与覆盖，文件
0600、目录0700。数据库错误只写私有诊断文件，不把私文、密文或动态对象名打印到终端。

检查顺序：

1. 验证归档、manifest、协议、迁移状态和 owner 索引元数据完整性。
2. 在目标集群生成全新临时数据库，从可信归档重放**仅结构**，得到经同一 PostgreSQL
   解析的预期保护定义；结束必删除临时库。未加载原件/个人表数据。
3. 独立 psql 连接开启事务，拒绝其他客户端连接，锁定清单中全部表；同一连接核对表
   集合、全部逻辑行指纹、有效权限、扩展、迁移和保护定义。没有跨连接检查/修改间隙。
4. 拒绝 queued/running 模型/解析工作、未过期的未消费同意、pending purge/cleanup，
   以及任何个人 allow_model_transmission=true。不会为了通过预检自动取消工作或
   伪造可能发送/预算事实。源实例在切换前必须停机/冻结，不能与副本同时运行模型。

CHECK 表达式会在 pg_restore 时等价改写（已实际发现数组 coercion 和 AND 嵌套差异），
所以不靠手写字符串替换来忽略差异。源结构指纹仍作为附加证据记录；恢复校验使用
可信归档在临时库重放后的完整函数/触发器/约束/列/索引定义。

## 事务与可见 heap 证明

只在全部预检通过后，数据库操作员在**同一独占事务**中临时停用三个具名元数据触发器，
重映射已验证 UUID 派生对象的 OID/filenode，并把 heap 置为待重建。原 owner、租户、
来源/版本/哈希、授权、发布历史、回执和预算不变；不删除重建元数据行来绕过防复活。

随即恢复全部触发器，通过原有 corpus guard 的实际 UPDATE/savepoint 校验完整分区、
pg_search 版本、列、tokenizer 与索引配置，再执行原可见 heap 协议：精确 owner 行集
临时保留 → 行数核对 → TRUNCATE ONLY/CONTINUE IDENTITY/RESTRICT → 原 ID/定位/哈希
写回 → REINDEX → 正常 guard/receipt hook 生成新 heap 证明。要求 heap 和 index
文件均确实变化、corpus generation 正常 +1；没有只靠 REINDEX 或名称相同冒认恢复。

结束前再次核对正常保护定义/有效 ACL、全部不可变投影和其余表的完整指纹，拒绝任何
来源、主体、成员、密钥、授权或历史回执变化。所有原件和引用仍在 Career 私有路径。
默认做完整 ROLLBACK 演练；只有显式 `--commit` 才提交。SQL/验证/锁超时、异常或进程
关闭均回滚，触发器状态也属于事务，不会留下长期关闭的保护。

```sh
python3 scripts/career_index_recover.py --directory "$BACKUP_DIR" --container "$RESTORE_CONTAINER" \
  --expected-archive-sha256 "$KNOWN_ARCHIVE_SHA256" \
  --expected-manifest-sha256 "$KNOWN_MANIFEST_SHA256" --audit "$PRIVATE_AUDIT"
# 完整回滚结果核对后，使用另一条新的 audit 路径并显式加 --commit。
# 尚未启动应用时，核对提交或恢复未知 COMMIT 回执：
python3 scripts/career_index_recover.py --directory "$BACKUP_DIR" --container "$RESTORE_CONTAINER" \
  --expected-archive-sha256 "$KNOWN_ARCHIVE_SHA256" \
  --expected-manifest-sha256 "$KNOWN_MANIFEST_SHA256" --audit "$PRIVATE_AUDIT" --check-result
```

## 日志与未知提交

audit 是私有 JSONL，先持久化目录项，再逐阶段 fsync intent、validated、prepared、
committed/rolled_back。prepared 包含完整新表指纹、正常保护/ACL 及物理身份映射，
不含正文或密钥。COMMIT 回执丢失时不重新执行恢复；`--check-result` 在离线目标验证
prepared 的完整状态和 heap 证明，一致才追加 commit_reconciled。已有日志不被覆盖。

该核对表示索引事务证据匹配，`application_recovery` 始终先为 not_verified。应用启动
后的正常写入会使 prepared 全量指纹变化；这不等于修复失败，也不能再把历史 prepared
当作当前整库不变的证明。数据、队列、身份和应用场景必须另测。

## 实际验收

- 原 161/dirty=false 归档，80 个相关逻辑表、344 个有效 ACL、1732 个结构定义。
  独立目标中先证实旧 OID 错配；新的可信结构重放与已恢复结构一致。
- 真实其他客户端、真实被停用的 credential guard、真实被改动的身份行均被拒绝，
  物理修改前没有 validated 阶段；负向实验结束已恢复原指纹/触发器。
- 完整新协议演练 ROLLBACK 后，80 表与备份的全部原指纹一致。
- 显式提交后再次核对通过；去除提交回执的独立日志样本可按 prepared 状态确认，
  追加 commit_reconciled，未重做事务。1 个 owner corpus 的新物理身份/heap 证明有效。
- 使用 PR #15 的精确不可变 app 镜像和原签名/加密身份，在独立网络/Redis/reader/
  frontend 上启动恢复应用。原 JWT 检索原版本成功，分数、quote、字符/Word 位置与原
  应用完全一致；同租户另一身份与跨租户身份拒绝，备份前已撤销来源的原 generation=1
  选择仍拒绝，没有借 tombstone 新代次的 422 来冒充授权拒绝。
- 五组件重启后原版本检索与认证 reader 就绪仍可用。随后仅删除恢复副本中的合成
  DOCX：旧原件/选择拒绝，后台 pending=0、receipt=2、chunks=0；原应用的原件仍在。
  删除后再次重启的拒绝状态单独记录。没有调用真实供应商。
- 当前 13 项工具/文件/目录/清单校验/安静状态测试通过（Python 3.9/3.12）。新脚本路径加入 backend CI；
  新准确提交的远端结果另核。没有把单个安静语料库当作全部用户/负载/恢复矩阵。

仍未完成：繁忙源库恢复、队列/未确认模型调用与备份后删除事实的安全重放、多个 owner
大规模/并发/性能矩阵、文件/Redis 归档恢复与完整浏览器路径。主目标的真实供应商、
向量/Agent、OpenViking、质量与费用等范围均保留，不能以本增量宣布十项任务完成。
