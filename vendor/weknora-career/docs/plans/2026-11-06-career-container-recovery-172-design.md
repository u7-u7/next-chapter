# 最新容器与完整逻辑恢复验收

继承 Draft #44 `ebcbe37351187d9bafa68d242ac9f2a4be9610ba` 和已批准十模块计划的第10项。旧容器/恢复证据为161，不能证明最新172。本次继续使用现有应用架构、数据库迁移、生产Dockerfile及备份/离线索引恢复工具；不部署生产、不合并main，不新增业务数据库依赖。

## 先修实际缺口

- 安静状态检查明确覆盖到172，纳入166投影/待处理外部责任、167召回、170独立改写、172评测意向/排队/在途；未知未来版本拒绝，不能只因旧字段为0就宣称安静。
- 结构保护包含视图定义，尤其171的memory依赖图；行数/列相同不能掩盖删改后的视图。
- 可信归档和manifest分别校验；以归档在隔离参考库重放DDL后的PostgreSQL正规化结构比较，不以源/恢复字符串细节差异放宽真实保护。
- 完整逻辑验证应覆盖全部public/career_private应用表及序列，而非仅旧80个Career相关表；清楚区分数据库、Redis AOF与文件卷。

## 镜像与资源

从包含本轮修复的精确提交生成不可变git archive，再构建app/frontend/private-reader，记录上下文/构建文件哈希、平台、镜像ID与实际base digest。保留默认AnyDoc、BrowserSkill、许可证检查与安全reader，不删功能换构建通过。

AnyDoc Rust输入前移到业务COPY与提交/版本ARG之前，生成header与archive配对保留，target增量缓存不写进镜像层；排除host生成的Rust产物。实际构建验证缓存和运行能力，不以静态检查代替镜像。

现有专用VM为4GiB，Docker数据分区仅约2.6GB空闲；先核对项目专用旧builder/cache，必要时仅清理本项目可重建缓存或使用根文件系统临时构建swap，记录并恢复，不删除应用卷/归档、不做全局prune、不重启现存源库。

## 独立干净栈

新Compose project、私有state目录、新postgres/redis/files卷及不冲突的loopback端口。空库安装172，核对实际扩展/迁移/dirty状态、五组件健康与生产nginx，不把HTTP200当整个应用通过。以合成账号走注册/JWT、私有reader新DOCX/PDF提取、Native来源授权/发布/检索、跨owner拒绝；默认无供应商调用。

## 冻结源与恢复副本

恢复包含最新已保存记录的合成源。冻结源API和全部模型/队列入口，保留原环境与签名/AES身份；如需关闭个人发送权限，先使用无OV endpoint/key且全部生成关闭的安全源配置，再经已授权合成账号的正规偏好流程关闭，若存在live合成投影，先经原授权API明确撤销并等待真实清理验证，再关闭发送权限；不能留下pending责任或伪造absence。快照后源在验证窗口继续冻结；不以旧快照覆盖任何备份后新事实。

同一exported snapshot保存整库custom归档、逻辑/ACL/结构/序列/扩展/迁移清单和双校验值。另行归档文件目录与Redis实际持久化状态（RDB或完整AOF目录，不把RDB伪称AOF），主密钥独立保管。源角色配置、所有owner数据/预算/nonce/已取消与unknown事实都应可核验，绝不清除发送事实换通过。

恢复目标是有专属label的新cluster/volume，导入前仅最终TCP ready可用，事务restore并保留ACL。离线先证明旧物理OID被正常读取拒绝，再按可信离线恢复事务重建/核对heap与BM25物理身份；不改普通读取为按名字接管。先ROLLBACK演练，再明确commit并核对prepared/commit证据。

首启恢复应用完全不配置OV地址/deployment/keyfile；仅enabled=false仍可能运行清理网络。其余生成、embedding、agent、rewrite、evaluation、resource检查全关，独立网络/Redis阻止隐式外发；不复制旧active队列当新授权。终态记录只读，不重置TTL、credentials/membership revision、nonce或预算。

## 应用层与边界

恢复后的真实nginx登录/原JWT、源原件SHA/提取/审阅/匹配、已批准DOCX/PDF、面试/路线/投递/记忆/评测历史、Native本地重检及同/跨租户隔离逐项对照。重启后重复关键读取与下载；最后只删除恢复副本的独立合成来源，核对派生拒绝/清理与再次重启不复活，原环境仍在。

人工质量、供应商轮换密钥/实际成本、完整忙碌恢复与备份后删除日志合并、全部设备/故障组合仍须继续完成；不把本次安静冻结恢复代替整个目标。若有实际在途源状态，当前工具拒绝而不伪造终态，另以明确恢复协议处理。

分工：恢复agent独占backup/index-recover/recovery-SQL及现有测试；Docker agent独占Dockerfile.app与根dockerignore；主agent执行Docker/SSH/PG、只读/登录验收、文档/整合与Draft交付。无竞争迁移和同文件并改。
