# 173配对恢复：数据库、非空原生文件卷及暂停队列

日期：2026-11-14。准确app/UI/private-reader镜像源码均为`b987a366d0712c2e2daff5d7d4cf5c7dd93f17b0`，复用既有默认AnyDoc/BrowserSkill构建。PostgreSQL/Redis沿用源容器准确image ID，在另一组专属标签、内部网络及新卷恢复；没有覆盖源集群或新建业务数据库依赖。全部内容明确SYNTHETIC，真实供应商调用0。

本例补的是普通WeKnora `/data/files` 和Redis真实持久化目录的配对恢复。Career原件本已存于PostgreSQL BYTEA，先前下载SHA相等的恢复证据仍有效；这里另外复验七份Career原件。它不是完整忙碌恢复、模型质量或整个十模块完成的声明。

## 真实入库与冻结窗口

先实际核对源Redis DB为0、default队列未暂停且pending/active均0、原生files卷为空。用当前依赖版本的官方Asynq Inspector PauseQueue/GetQueueInfo暂停专属队列，没有手写Redis内部键。

沿正常Owner JWT创建普通文档KB，使用local存储、keyword=true，其余向量/wiki/graph索引关闭，不设置embedding/summary模型；正规multipart上传93字节的明确合成TXT。上传200、knowledge=parse_status pending，磁盘确有一份原件；正规下载200，内容/SHA与上传文件一致。这里不是Career材料发布到普通KB，也没有把上传算作解析成功。

官方Inspector读到恰一条真实`document:process` pending，active=0、paused=true、retried=0；核对task ID/type/payload SHA，以及payload中的knowledge ID、file path SHA与数据库原件一致。keyword索引执行本身仍需要embedding；本例不执行该任务，不创建fake embedding或冒充关键词就绪。

停止源app/frontend/private-reader/fixture后，额外核对全部Career quiet计数0、数据库其他client peers0、private corpora0。quiet检查没有覆盖普通待解析文件队列，因此暂停/active=0是另行核验的约束。调用现有snapshot工具，在同一导出快照中生成数据库归档、186表/15序列、1915授权对象及4567保护定义的v3指纹。归档后源全部表/序列/ACL/schema仍与清单一致。

源Redis正常停止、exit=0后，归档整个`/data`目录，实际四份文件含multipart AOF manifest、base.rdb、incr.aof及独立dump.rdb；没有把RDB说成AOF。原件文件卷在无写入者时独立完整归档。三个归档及冻结窗口、镜像/卷标识、原件/队列绑定写入私有配对清单。

| 私有归档 | 实际大小 | 核对 |
|---|---:|---|
| PostgreSQL custom dump | 1,074,730字节 | exported snapshot、173/dirty=false、v3逻辑/授权/保护定义 |
| 原生files tar | 10,240字节 | 一份93字节原件、路径/字节SHA/mode/uid/gid |
| 完整Redis目录tar | 5,447,680字节 | 四份实际持久化文件及完整目录，未选择性重造队列 |

私有配对清单SHA为`8efa472d3aa672c6a1f3670b4038cedda531093872001a211d9e97dcad0e814a`。原始归档、环境、密钥和含私人记录的机器证据均在Git之外，主密钥单独沿用，不把备份当作可丢弃密钥的理由。

## 独立目标与数据库门禁

目标PostgreSQL满足恢复容器命名及所有权label约束，角色名/引擎与源一致，但密码可独立生成；等待最终TCP health后，仅在新空集群以template0建库。用`pg_restore --single-transaction --exit-on-error --no-owner`导入，保留ACL，没有`--no-acl`。

文件和Redis恢复到各自新空卷，应用启动前复核全部普通文件路径、长度、SHA、mode、uid、gid与归档相等。解包明确拒绝绝对路径、上级路径、链接和设备条目。

| 现有工具门禁 | 实际结果 |
|---|---|
| strict verify | exit0，新cluster ID，186表/15序列、迁移/扩展/ACL/schema通过 |
| 默认离线ROLLBACK | exit0，所有表和序列原数/原哈希不变 |
| 显式COMMIT | exit0 |
| 同audit check-result | exit0 |

private corpora=0，本例严格预检应直接成功，没有预期的物理身份失败，也没有重建任何私有索引；不能借用另一份非空172证据冒称本例完成了BM25重建。

先仅启动目标PG/Redis。官方Inspector确认恢复的队列仍paused=true、pending=1、active=0；原task ID/type/payload hash/knowledge ID/path hash/max-retry/retried逐项相等。不是新空Redis，也不是重新POST制造同名任务。

## 五服务、原身份和完整重启

目标首启使用精确小写`AUTO_MIGRATE=false`、`AUTO_RECOVER_DIRTY=false`，沿用JWT/AES/reader身份，挂相同`/data/files`路径；使用stock b987默认关闭配置，不挂源合成诊断启用YAML，清除OV目标。所有生成保持关闭，不能仅依靠enabled=false却保留可工作的清理目标。

五服务实际healthy、私有reader认证就绪后，原JWT经真实nginx读取27份完整业务JSON，与冻结前逐份相等；覆盖五份诊断报告的报告/建议/决定、投递记录/事项/历史、简历列表/版本。八份原件下载的长度和SHA全部相同：原生文件卷一份、Career BYTEA七份。偏好本体/UTC用量相同，许可关闭、reservation仍10；配置相关可用模型目录因目标默认关闭而不冒充完整响应相等。

然后真实停止并启动目标全部五服务，PG/Redis先就绪，确认暂停状态后再启app/reader/frontend。原JWT的27份JSON和八份下载校验再次通过；队列仍为同一pending任务、retried0、active0。备份前已删除来源的七条读取路径仍404且private/no-store，删除未复活。

正常表单再次登录也成功。浏览器看到恢复的普通KB和一份文档；点击卡片因未配置模型进入设置，取消而没有保存，不宣称浏览器文件列表下载已通过（原件下载由正规API实测）。见[恢复KB入口](evidence/2026-11-14/paired-native-kb-desktop.png)。

随后在Career页面打开已保存诊断历史，部署disabled/个人发送关闭时仍能读四份历史；原完整报告的三种个人决定与原持久记录一致，70字符原文和[0,24)高亮完全相符。手机390px无溢出，定位文字3px焦点。见[恢复历史与引用](evidence/2026-11-14/paired-history-reference-mobile.png)。此b987 UI不含后续登录标签/投递分页修复，不扩大版本声明。

数据库全量指纹是在应用首启前对照；首启后的登录、访问和正常维护允许改变其各自元数据。运行态证明是上述完整业务JSON、下载及队列语义事实，不要求live AOF目录、Redis DBSIZE或全部文件mtime永远不变。应用入口会chown文件目录，因此不把首启后全文件系统元数据不变作为通过依据。

## 源恢复与收尾

对照完成后停止临时目标五服务并保留新卷，取消其两条专用SSH转发；目标数据仍保留恢复时的暂停历史状态，不自动恢复执行任务。没有删除/重灌源卷或改用户Docker上下文。

源解冻前，再次核对186表/15序列/ACL/schema全部仍等于原清单，证明目标导入、启动和浏览器写入没有触碰冻结源。恢复源五服务后，原JWT的27份JSON及八份原件校验仍相等。仅对本轮自建原生文件经正常cancel-parse API明确取消，成功出队，再用官方Inspector确认空闲后恢复源队列原先未暂停状态；文件保留且parse_status=cancelled，不伪装解析完成。

源取消发生在恢复对照完成之后，没有回写成旧快照的事实；目标仍停机/暂停，不把旧任务当作新发送许可。源fixture重启后进入新epoch，计数0；旧epoch此前有三次合成请求，不能把新0当作从未调用。预算仍10，真实供应商0。十一容器stdout/stderr的已知运行秘密及JWT模式扫描通过，浏览器空间已关闭，源五服务健康。

## 保留的失败和未测范围

首次读取脚本把原件detail响应漏解data封装，在冻结前失败；只重读原来源，没有重复创建KB。只读helper二进制更新被文件权限拒绝后，另存新版本并核对SHA，没有改队列键。第一次解包缺少Docker stdin连接，读到空输入而失败在提取前；保留原错误，在同一组已标记空卷补上stdin后恢复，没有另建目标或覆盖部分数据来掩盖失败。

本例是安静冻结、未执行的合成原生文件任务和指定现存业务历史的配对恢复。未验证活跃模型调用重放、完整忙碌故障、备份后撤销/删除日志合并、真正模型/embedding解析质量、全部业务下载及成本；不把暂停队列转成新的用户同意，也不据此完成整个清单第10项。
