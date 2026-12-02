# 完整174容器与173配对恢复升级验收 · 2026-11-15

本轮补十模块计划第10.4项的当前容器/升级证据，并修复实际浏览器发现的保留设置回调问题。所有材料和历史模型响应仍为SYNTHETIC；本轮没有真实供应商请求，不据此完成真实模型、人工评测或整个十模块目标。

后续已复用85dd镜像完成实际容器自动级联及含非空策略/消费回执的174→174配对恢复，见[后续174清理/恢复证据](RETENTION174_RESTORE_ACCEPTANCE_2026_11_15.md)。本页保留此前173→174案例的独立范围与当时未测项。

## 准确源码、镜像及默认配置

先按准确`4ec4a505d7a696deb6f2301f1343fe505fb27225`构建完整三镜像并完成新卷0→174启动。浏览器随后发现期限保存已提交但页面修订不更新；修复提交为`85dd32127254caeb59a7e8feeb5adb1f7059359c`，再次构建三份镜像。最终业务代码验收使用85dd；其后的文档提交不能被冒称镜像内业务版本。

| 最终镜像 | 实际不可变ID |
|---|---|
| app | `sha256:4c865cfcff20f2958de5c7a109fa8e276b7bf4262591202bbb1e98a25e1340d7` |
| frontend | `sha256:b653b0c69b4d96c6f9f304d962850c607906d80de61bca058d0735fdb72038b2` |
| private-reader | `sha256:7b98028369b3dbba5760b711003b7da7b45255865f49b8f8b4157a050db1bb0c` |

两次均使用干净提交的`git archive HEAD`及`git archive HEAD:frontend`作为各自context根；记录归档SHA，无本机脏文件、node_modules、密钥或env覆盖。官方三个Dockerfile和锁文件不变，保留原缓存/mirror参数、`linux/arm64`、默认AnyDoc及BrowserSkill，不以关闭原生能力简化构建。app完整COMMIT_ID和UI完整VITE_FRONTEND_COMMIT分别绑定上述源码，运行容器image及OCI revision逐项核对。

实际运行确认Go1.26.11、BrowserSkill0.3.1、认证private-reader就绪。app内`config/config.yaml` SHA与源码stock模板相等，**没有私有operator YAML挂载或provider fixture**；诊断与自动清理均默认关闭。4ec首轮UI构建9分27秒，85dd重建6分55秒，均保留大chunk提示；Docker既有RedundantTargetPlatform提示也未隐藏。

机器摘要见[已脱敏证据](evidence/2026-11-15/full174-upgrade-proof.json)。镜像留在验收主机，没有发布到外部镜像仓库。

## 全新栈与真实表单发现的修复

独立project/network/命名卷启动官方完整Compose五服务；内部网络使用本轮独立SSH转发访问，未修改用户其他端口。正常注册/登录后核对：实际SQL174、dirty=false、三张retention表及scan_cursor存在；无策略revision0/days0/disabled，maintenance_available=false，个人发送false、模型预算预留0，原生解析就绪。

4ec浏览器填写1天并点击“保存期限并停用自动清理”，服务端已返回revision1，但页面仍revision0。Vue会代理写入状态的对象，原实现拿状态代理和原始pending对象比较，成功和未知结果回调都被丢弃。“立即核对并停用当前策略”是另一条独立流程，早先对它的通过不能覆盖这次保存按钮问题。

85dd改为赋值后读取状态中保存的引用，并先校验停用响应的完整shape、预期下一修订、disabled和相同字段，再清理pending。即使HTTP成功但payload不确定，也保留原请求核对和未知状态；新写入会清除旧成功提示。相邻个人偏好/凭据控制器经只读检查未发现同类引用比较。

- 两个新增回归均先在缺陷实现失败：真实Vue reactive状态下旧修订1不变、以及异常成功响应把未知状态丢弃；随后修复通过。
- 覆盖正常保存、网络未知，以及负进度、仍enabled、错误修订、错误字段等不确定响应；保留原请求字段，不自动重发。
- 按CI同一Git pathspec，45个Career视图/嵌套面试/组件测试文件，**652项通过，零失败/跳过**。保留控制器10项包含在内，不重复相加。
- 完整`build-with-types`通过，正式构建37.53秒。第一次新增测试的类型检查曾因断言收窄报TS2339，调整测试断言后通过；没有用类型断言掩盖生产不确定性。

同一新栈保卷停机后换成85dd三镜像，五服务healthy；原JWT及已保存revision1完整JSON不变。再次实际浏览器保存2天，**不刷新即显示revision2与成功提示**；reload仍为2天/disabled。390px明色、1200px深色截图已查看，页面无横向溢出。不是完整屏幕阅读器或全部对比度验收。

实际CI对应命令范围：

```sh
git ls-files -z -- 'src/views/career/*.test.ts' 'src/components/career/*.test.ts'
npm test -- <上述实际45个文件>
npm run build-with-types
```

## 当前173源的一致备份与独立恢复

原验收实例保持b987/SQL173，不将它冒称已原地发布85dd。迁移在新标签、独立cluster/network/三卷的恢复副本进行。

冻结前使用原JWT重新捕获27份完整JSON、8份原件长度/SHA和7条已删除404/no-store路径；个人发送false、已预留10次、SYNTHETIC fixture请求0。官方Inspector确认队列unpaused且pending/active/retry/scheduled均0，再暂停并停止本轮源app/reader/fixture/frontend。

quiet全0、无其他数据库客户端后，正式工具生成当前173/v3逻辑备份：**186表、15序列、1915 ACL项、4567 schema定义**。随后Redis正常停止，归档原生files卷及**整个multipart AOF持久化目录**：files归档10240字节，含1份93字节真实原生文件；Redis归档12677120字节，含manifest/base/incr及dump共4份文件。配对来自同一冻结窗口；本轮队列没有pending任务，不套用早先“恢复一条pending任务”的结论。

新目标仅在带`weknora.career.recovery`准确标签的独立资源内恢复；DB用template0、单事务pg_restore并保留ACL。文件和Redis仅向新空卷解包，逐份路径/字节SHA/权限/UID/GID核对；应用入口后续正常chown不被宣称为文件元数据始终不变。

应用启动前，当前工具对173副本的严格v3预检、默认ROLLBACK、明确COMMIT和check-result全部退出0；回滚后186表/15序列重新与快照相等，目标cluster与源不同。private corpora=0，因此没有重建索引的声明。原生files与整个AOF均已恢复，官方Inspector核对暂停且空闲的逻辑队列与冻结状态一致。

## 173→174启动、旧历史与五服务冷重启

恢复副本使用最终85dd app/reader/UI三镜像、源JWT/AES身份、相同文件挂载路径和stock YAML。仅本轮明确允许正常迁移，AUTO_RECOVER_DIRTY=false。实际SQL从173迁到174且dirty=false，三张retention表及游标列存在；旧账号没有保留策略，正常返回revision0/disabled/service-off，不将新增默认值当数据丢失。

第一次启动及随后**全部五服务停机/启动**（同容器ID、实际Linux PID变化）后均验证：

- 原JWT的27份完整JSON相等，覆盖旧报告/建议/决定、来源、投递列表/事项/历史；不是只有计数相同。
- 8份下载长度及SHA相等：7份Career BYTEA原件、1份原生files卷文件。
- 旧删除的7路仍404/no-store，没有复活；个人发送仍false，预留10次，未新增预算或模型发送。
- 原生reader就绪，诊断及原件清理默认关闭；没有启动SYNTHETIC provider fixture。

冷重启后正常表单登录，浏览器选旧PDF版本及已有报告，读取3条建议和原有接受/忽略/待确认状态；模型部署关闭仍能读取历史。手机390px定位的24个Unicode字符与冻结前API引文逐字相同，PDF第1页、原文69/人工审阅963范围仍显示，未生成新报告或新决定。

## 原实例复核与资源收尾

两组临时五服务目标停机保卷，四条所属SSH转发取消，浏览器空间关闭。原实例仅先开PG/Redis；在解冻应用前，**全部186表、15序列、ACLv3与SCHEMAv3指纹仍与冻结快照相等**。之后恢复原五服务及fixture，原JWT27份JSON/8份下载/7条404再次相等；默认队列恢复原来的unpaused/empty，fixture新进程epoch请求0、预算仍10。原实例仍为173，不伪装成main已发布174。

构建器停机，安全移除仅本轮创建的4GiB临时swap；没有删旧镜像、旧卷或其他服务。私有数据库、配对归档和原始日志保留作复核，不随仓库发布。

## 远端CI与未完成范围

85dd的三个工作流均在启动前failure，实际job steps=0，检查注释一致指向账户付款失败或spending limit。不是测试断言失败，也不能算远端CI通过；未改账单/保护、未手动重复重跑。

- [Frontend 43620515369](https://github.com/u7-u7/weknora-career/actions/runs/43620515369)，job132524942601。
- [Native 43620515358](https://github.com/u7-u7/weknora-career/actions/runs/43620515358)，job132524942678。
- [Backend 43620515531](https://github.com/u7-u7/weknora-career/actions/runs/43620515531)，job132524943144。

本轮是**173配对恢复后升级174**；不是含非空策略/消费回执的174→174完整备份恢复。容器中只验证默认关闭/停用保存，自动到期级联擦除的本机及PG证据仍见[原件保留验收](SOURCE_RETENTION_ACCEPTANCE_2026_11_15.md)，不能自动升级为本轮容器删除通过。非空向量/混合/OV恢复、繁忙/备份后撤销合并、完整十五业务路由/VoiceOver、真实供应商/人工标签和货币成本仍未完成。旧DeepSeek/百炼密钥尚未撤销，仍不使用。

![修复后手机保留设置](evidence/2026-11-15/full174-retention-mobile.png)

![修复后深色桌面设置](evidence/2026-11-15/full174-retention-dark-desktop.png)

![升级副本旧原文引用](evidence/2026-11-15/full174-upgraded-reference-mobile.png)
