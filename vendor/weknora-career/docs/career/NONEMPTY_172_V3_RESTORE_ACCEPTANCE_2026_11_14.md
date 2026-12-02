# 非空172/v3独立恢复与恢复副本撤销、删除初验

日期：2026-11-14。本页记录一份明确标记 SYNTHETIC 的 DOCX 私有关键词来源，经非空 owner corpus 的 v3 恢复后，在真实容器、nginx、JWT 和浏览器中的指定路径。不代表全部模块、十五路由、完整故障矩阵或真实模型质量通过。

## 静默源快照与独立目标

源为 [7a五服务验收环境](CLEAN_CONTAINER_172_ACCEPTANCE_2026_11_14.md)。使用工具提交 `101b91bfd43b511e499352273bb615b2917c11fc`，保持个人发送许可关闭，停止该新验收项目的 app/private-reader/frontend，数据库和 Redis 保持运行。版本适配的模型许可、在途任务、有效未消费意向、清理和投影计数均0；源原有一份已发布 corpus，物理身份与 heap 均匹配。

实际生成外层 logical-backup/v2、ACL/schema覆盖均v3的新快照：172/dirty=false、182张应用表、15个序列、1899个授权对象、4455条结构定义。归档、manifest双哈希和私有诊断在Git外保存，原件、凭据和认证会话不提交仓库。

目标为独立 PostgreSQL 集群，不复用源容器或数据卷。源数据保持冻结至目标检查完成；同一一致读取窗口内，源182张表、15个序列、ACL及结构再次与快照完全相等。随后才恢复源五服务，原配置和卷保留。恢复自身应用后的正常启动维护不被包装成“源此后永远没有变化”。

## 非空物理身份与v3保护检查

| 检查 | 实际结果 |
|---|---|
| 严格预检 | 表、序列、ACL、结构、迁移和扩展匹配，但旧物理身份不匹配；按预期退出1，没有按名称绕过正常读取保护 |
| 列授权负例 | 在目标事务内增加列读取授权，v3拒绝，事务回滚 |
| RLS负例 | 在目标事务内启用RLS，v3拒绝，事务回滚 |
| 策略负例 | 在目标事务内增加策略，v3拒绝，事务回滚 |
| 默认ROLLBACK | 对实际一份 corpus 执行离线重绑定/重建后回滚，退出0；随后182表及15序列仍匹配原快照 |
| 显式COMMIT | 新独立audit路径，退出0；audit包含 intent/validated/prepared/committed/verified |
| check-result | 按prepared/committed事实复核，退出0，不靠再次提交猜测结果 |
| 最终身份 | corpora=1，identity_mismatch=0，heap_mismatch=0 |

该场景确有非空 owner corpus，与173空索引快照的零DDL场景分别记录。上述离线工具结果自身仍不是应用读取成功；后续正常权限路径另行验证。

## 恢复容器与原身份读取

恢复目标运行准确 `7a02ca48605516c3126333a9e854e0c28cc97d40` 的 app、private-reader 和 frontend 镜像，连接独立目标 PostgreSQL 与新建 Redis。沿用源签名/AES身份，关闭自动迁移，实际后端为 Go1.26.11。Redis为空实例，文件卷也为空，不声称导入旧业务队列或恢复非空文件卷。

通过恢复目标的真实 nginx，原 JWT 无需重新登录即取得与源完全相等的关键词完整JSON（包括分数、quote和locator）及提取完整JSON，原 DOCX 下载字节SHA也相同。私有 reader 实际就绪，reserved_requests=0，个人发送许可仍关闭，没有真实供应商调用。

浏览器随后正常输入原合成账号凭据登录，选择已恢复来源、查询 Python 并打开原文定位，没有注入身份或替换API。实际 `[0,70)` 高亮逐字等于原提取文本，两个 DOCX 正文块仍可核对。桌面实际宽1200、手机390×844，均无横向溢出；手机Tab到“关闭原文”，显示3px焦点轮廓。这是独立于原JWT重读的浏览器登录证据，不把新登录的token称为原token。

已查看的合成页面截图：[桌面引用](evidence/2026-11-14/nonempty172-v3-browser-desktop.png)、[手机引用](evidence/2026-11-14/nonempty172-v3-browser-mobile.png)。

## 恢复副本撤销与物理清理

仅在恢复副本，经正式撤销接口撤销该policy。返回200、status=tombstoned、generation=2、authority=revoked，source为null、title为空、chunk_count=0。墓碑读取仍是200脱敏元数据，不要求不存在的404。

使用原selection/generation=1检索返回409；generation=2不是合法检索选择，不能拿它的422替代权限撤销验证。初次验收脚本曾预期404而失败，保留失败后按实际契约记录409，没有重复撤销或修改产品来迎合预期。

直接检查声明对象：source binding、共享corpus行、legacy行及该owner动态表行均0；原publication已retired，purge达到verified_online，存在一条重建receipt。catalog仍保留一份owner corpus，物理身份和heap均匹配。单policy撤销不要求删除整份corpus，也不把“publication已retired”或“数据库行已删”当成在线物理清理已经验证。

## 正式删除与重启后不复活

随后在恢复副本通过正规删除影响预览及明确确认执行源删除。原件和提取路径404；同一apply键重读成功，结果为db_absence_verified/not_recalled。该结果不证明备份、WAL、远端或已下载副本擦除。

重启恢复副本的 app、reader、frontend 后，专属reader网络命名空间和认证能力重新就绪。原JWT读取仍得到脱敏墓碑；原selection仍409，已删除原件及提取路径仍404，预算仍0。与此同时，源实例的原关键词完整结果仍可正常读取，证明此次撤销、删除只作用于恢复副本。

## 未由本页证明的范围

当前是一份短DOCX/一份关键词corpus、空Redis与空文件卷的隔离恢复，不是全部非空业务历史、原队列、非空文件卷、跨用户浏览器切换或在途故障的完整验证。真实DeepSeek/百炼、人工相关性/引用质量和Native/OpenViking同条件质量仍未验收，原供应商密钥未撤销，真实调用保持关闭。不据本页勾选十项完整目标。
