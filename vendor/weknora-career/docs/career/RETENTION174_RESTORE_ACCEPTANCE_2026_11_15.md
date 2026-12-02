# 174自动级联清理与非空授权配对恢复 · 2026-11-15

本轮补[前一轮174验收](FULL174_UPGRADE_ACCEPTANCE_2026_11_15.md)明确留出的两个缺口：实际容器自动到期级联，以及含策略/已消费授权/事件/游标/防重放事实的174→174恢复。复用准确`85dd32127254caeb59a7e8feeb5adb1f7059359c`三镜像（Go1.26.11、默认AnyDoc/BRS及认证原生reader），没有修改业务代码或重建镜像。

后续已补[非空向量／混合检索完整容器恢复](VECTOR174_RESTORE_ACCEPTANCE_2026_11_15.md)，仍使用合成数值并单独限定质量/规模边界。本页的private corpora=0范围不随之后的证据扩大。

仍只覆盖`sources/v1`原件及依赖。材料与先前模型历史均为SYNTHETIC；本轮真实供应商请求0。独立资产保留、真实模型/人工质量和整个十模块目标仍未完成。机器摘要见[脱敏证据](evidence/2026-11-15/retention174-restoration-proof.json)。

## 隔离、时间与真实依赖

复用上轮已停机保卷的独立174副本，正常新账号注册/登录；原173验收实例始终未参与修改。只在该副本临时挂载由stock模板生成的公开配置，**唯一差异是career_retention.enabled=true**，其余生成/外部服务仍关闭。个人发送false、该账号请求预留0，没有provider fixture。

通过正规HTTP建立：

- 一份待到期PDF、一份未到期PDF和一份人工JD，标题/正文均显式SYNTHETIC。
- 真实Redis队列和认证本地reader完成待到期PDF解析；对解析文本与JD分别保存人工审阅r2，以真实引文中的Python作为受控fixture。
- 由两个固定审阅版本创建材料匹配报告，再创建并明确确认其来源关联记忆；另建无来源关联的独立记忆。原生用途许可与模型/OV发送授权分开，没有外部发送。

仅对精确新建的SYNTHETIC旧PDF/JD两条document.updated_at回填49小时，校验所属tenant/subject/标题/影响行后才预览；未到期PDF不回填。**这是受控过去时间fixture，不是实际等待24小时**，没有缩短生产一天最小期限或改变数据库时钟。

## 浏览器授权与容器自动擦除

正常表单登录，设置简历1天、JD0天。完整预览只包含1份到期简历；列出extraction、structure、match、memory、resume共5对象，记忆计数1，不含0天JD或独立记忆。长期同意默认未勾选，确认按钮不可用。

展开完整影响并单独勾选长期级联同意后，实际浏览器只发出一次确认POST。仅将该请求的preview ID、digest及原UUID幂等键私下保留，用于恢复后的同请求重放；未将Authorization头或原键发布。服务端保存启用revision1，真实后台下一轮完成清理，页面显示累计1。

随后“保存期限并停用自动清理”立即显示revision2与成功提示，清理计数仍1。源上实际核对：

- 原件、版本、BYTEA、解析run/output、简历结构及快照、匹配及快照、关联记忆/快照/来源链接共**12张正文相关表的指定对象均0**；10条对应GET/下载/历史路径404/no-store。
- 未到期PDF及原字节、0天JD及其人工审阅、独立记忆仍存在。匹配删除没有连带删掉JD原件或独立资料。
- policy累计1、事件1且memories=1；scan_cursor与事件root_hash等于约定的owner/kind/rootID SHA-256。事件与进度不含原件标题/正文。
- 原上传请求的相同文件、标题、UUID键重放仍404。document receipt保留deleted=true、document/version引用NULL、fingerprint空；结构/匹配/记忆的最小回执也保留。
- 同一原确认返回applied_revision1和**当前disabled revision2**；换UUID键409，读取旧预览409。没有重新启用。

本fixture未发布native索引或OV投影，两个待清理责任计数0仅表示此案例没有新增这类债务，**不是索引/远端擦除证明**。数据库删除不保证过去备份、WAL、下载或提供方副本擦除。

## 关闭部署开关与174一致备份

明确停用数据库策略后，副本恢复stock配置（只撤去临时YAML挂载），维护开关false；策略/事件/游标/已消费授权/防重放回执未变。原确认已自然过五分钟有效期，仍能在部署关闭时恢复applied1/current-disabled2；不把服务关闭误当数据库策略自动停用。

冻结前捕获新账号6份、旧账号27份及旧账号默认策略1份，共**34份按身份读取的完整JSON**，以及新旧共9份下载长度/SHA。旧账号对新preview为404且自己的策略仍revision0/计数0，数据不串账号。全部未消费预览0、所有quiet174谓词0，再暂停空闲队列、停止副本app/reader/UI。

正式snapshot工具生成174/v3备份：**189表、15序列、1929 ACL项、4647 schema定义**。非空策略revision2/disabled、事件、hash游标、已消费授权和各类墓碑/最小回执均包含；生成后全部源指纹再次相等。正常停Redis后归档同一冻结窗口的原生files卷及**整个**持久化目录：

| 内容 | 归档字节 | 实际内容 |
|---|---:|---|
| 原生files卷 | 10240 | 1份93字节原生文件；Career原件仍在数据库BYTEA |
| Redis持久化目录 | 14274560 | manifest/base/incr及dump共4份文件；冻结时队列paused且pending/active/retry/scheduled均0 |

归档SHA与数据库dump/manifest绑定保存，私有env、原始授权键及备份不随仓库发布。

## 独立174恢复、应用重读与冷重启

新建带准确recovery标签的独立cluster/network/三卷，PG/Redis使用新密码，应用JWT/AES身份保留。template0、单事务pg_restore、保留ACL；只向新空卷解包，逐文件路径/长度/SHA/权限/UID/GID核对。

应用启动前，当前v3工具的strict preflight、默认ROLLBACK、COMMIT及check-result均退出0；回滚后全部189表、15序列、ACL与schema相等，目标cluster独立。private corpora=0，未声明重建索引。完整AOF启动后，官方Inspector逻辑队列与源冻结状态相等。

准确85dd五服务使用stock配置、AUTO_MIGRATE=false、AUTO_RECOVER_DIRTY=false启动，默认维护关闭。直接SQL确认174/dirty=false；此配置下system/info可省略db_version，不以省略字段推断丢失迁移。首次启动及**全部五服务实际停机/启动**（同容器ID、新Linux PID）后均验证：

- 34份按身份JSON完全相等，9份下载长度/SHA相等，包含原生文件与Career BYTEA。
- 7组原始记录逐字段相等：policy、consumed preview、events及document/structure/match/memory receipts；含scan_cursor、digest、request_key hash、消费时刻/修订与明确同意事实。
- 本轮10条加既有7条已删除路径仍404/no-store；本轮12张正文表仍0。原上传键仍404，未复活原件或派生数据。
- 已过期的**实际浏览器原请求**重放仍applied1/current-disabled2；异键409，旧预览409，跨账号preview404。恢复未成为新的删除授权。
- 模型预留表的完整指纹与冻结快照相等，旧10条事实保持，该新账号仍0；不只比总数，也未退回或新增预算。

冷重启后正常表单登录，设置页显示停用修订2、累计清理1、事件1和服务未配置；390px页面无横向溢出。简历列表只见未到期PDF，记忆列表只见独立候选，关联记忆未复活。截图均已查看。

## 验证脚本调整与收尾

没有为验收修改业务实现。首次时间fixture的psql-q隐藏了UPDATE命令标签，已通过返回ID及年龄读回确认精确两行成功，未重复回填；CDP事件监听需在同次脚本启用，最早未消费预览自然过期并由维护清理，冻结前确为0。恢复验证首次误要求关闭迁移时仍返回db_version，改为直接SQL核对；冷重启首次对五位小数时间使用旧Python ISO解析器失败，改用数据库typed clock>expires_at，在**同一批已重启PID**继续核对，没有重启服务或改变时钟来修正观察。

恢复副本停机后，冻结源只先开PG/Redis；全部189表/15序列/ACL/schema仍与快照相等，再解冻stock应用，34份JSON/9下载/清理及原确认状态复验通过。最终两个174五服务栈均停机保卷，四条所属转发取消；本轮无构建、无临时swap，正常浏览器空间已结束。原173实例仍五服务healthy，本轮未修改它。

业务源码/三镜像仍为85dd，本轮只新增证据文档。源码与证据持续保存在正式PR #46，未将本地文档当已上传，也未将PR当已合并。

## 尚未覆盖

独立投递/评测/无原件关联资料的自动保留、所有依赖类型与在途消费者的完整矩阵、非空向量/混合/OV恢复、繁忙与备份后撤销合并、完整业务/VoiceOver、真实供应商/人工标注质量与货币成本仍待。旧DeepSeek/百炼密钥未撤销，继续不调用。此次正常空闲恢复不会被用来支持活跃模型任务自动重放。

![长期级联预览与未勾选同意](evidence/2026-11-15/retention174-cascade-preview-desktop.png)

![恢复冷重启后的持久清理进度](evidence/2026-11-15/retention174-restored-progress-mobile.png)
