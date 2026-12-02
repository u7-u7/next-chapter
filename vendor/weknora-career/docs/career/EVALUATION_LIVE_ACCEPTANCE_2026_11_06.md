# 同语料检索实测验收 · 2026-11-06

继承 Draft #43；[设计](../plans/2026-11-06-career-evaluation-live-design.md)提交 `68cdb90ad`，[协议](EVALUATION_LIVE_CONTRACT.md)为 migration 172。新增的是实际检索运行，不是给人工提供商标签改名。

**真实执行不等于真实质量：所有材料均为明确 SYNTHETIC，OV embedding 为 loopback 合成服务，没有人工相关性标签，也没有付费供应商调用。所有质量指标仍为 null；十模块目标未完成。**

## 实际环境与完整输入

沿用现有本机 PostgreSQL 17 / ParadeDB 容器和已认证 SSH 转发，没有新建应用数据库或重启 VM。应用库 171 clean→172 clean；迁移使用官方 `database.RunMigrationsWithOptions`，dirty 自动恢复关闭，无 force。迁移前 pg_dump 归档 1,084,770 bytes，TOC 验证通过，未做整库恢复。

API 18140、Vite 16201、既有 Redis 6415 的专用验收 DB13、真实 OV 0.5.3 在18105、合成 embedding 服务18106。OV健康接口实际返回0.5.3、trusted身份及根密钥要求。配置、账号、备份、密钥和原始日志均在仓库外私有缓存。

三个已确认记忆分别描述 Go 事务练习、Vue 可访问性练习、Docker 恢复练习，每条有独立 Native 用途/期限及单独确认后的真实 OV ready 投影。使用完整三条语料、四个固定问题、相同 K=2 和用途。确认前读取完整请求、hash、投影与查询清单，不发生检索；确认后每个案例只发送一次。

## 正式 API、Redis 与浏览器证据

| 场景 | 实际结果 |
|---|---|
| 正常整批认证 API | run `83213b1c-b4ee-4559-a206-900b2fb1d2bf`，Native 与 OV 各4个案例成功，完整目录/问题/披露摘要一致；跨 owner404、未同意422、K越界拒绝；同键恢复无新查询，不同键不能再次确认 |
| 实际浏览器整批确认 | run `2b2e779b-1a62-422c-a04a-1fa69d2d6bc9`，手选3个投影/K=2→完整披露→未勾选默认→明确确认→queued→只读刷新后两臂全部完成。原始分数独立展示，建索引耗时单列，人工标签仍为空 |
| Redis暂停＋API重启 | run `7b39b4b2-8dd6-4b93-adaf-330f0f023639`，真实暂停DB13/default队列，确认后保持queued且无新查询；优雅停止并以同一最终业务实现重启API，原记录仍queued；恢复队列后4条各发一次，同键恢复不重发 |
| 排队取消＋迟到任务 | run `c4a101f6-8654-48c8-b13f-94c1a2dc0e71`，队列暂停时确认再取消，恢复后实际任务被worker取到但不执行Native/OV，新增查询0，最终cancelled/skipped。队列已恢复，pending/active均0 |
| 成功空排名 | 独立单案例集合 run `511eecf9-04bc-4c83-b227-58e2cc2d6752`，Native成功且空数组、observed_cases=1/returned_count=0；浏览器显示“已完成，实际返回空排名”，不冒充失败或未观测；OV正常执行，质量指标null |
| 持久只读恢复 | 服务重启、浏览器reload后从服务器读取原批次，原Native排名/score/耗时与逐case结果不变，过了5分钟预览期限仍可读取完成历史；无自动确认/查询 |

实际合成 provider 计数：投影前embedding62，3个真实ready投影后65；三次4案例成功批次加12次、空排名批次再加1次，最终78。chat_requests始终0。应用中evaluation_recall可能发送预算13条，成功run4、取消run1，所有新Native临时schema为0。上述次数不是token或账单成本。

Native与OV的毫秒值只用于证明服务端实际测量并保存，不是模型性能或可推广速度结论。OV合成embedding的排序刻意没有质量含义，不能根据截图中的排名宣布优劣。

## 代码与真实数据库验证

| 验证 | 结果 |
|---|---|
| 全部Career仓储真实PG，`-race -p1 -count=1 -v -run '^TestCareer'` | 289顶层通过，0失败/跳过，234.362秒；包含新批次状态/权限/预算/取消/来源竞争/墓碑及旧链回归 |
| 真实pg_search专用6项，`-tags career_native_index -race ... -run '^TestCareerEvaluationNative'` | 6顶层通过，0失败/跳过，15.627秒；含50个真实查询共享一个索引、跨owner/manifest分数不污染、历史修订、全部来源/用途/边界、期限/取消/驱动错误与DDL回滚 |
| 公式pin后的live与历史预算定向 | 8项真实PG/纯计算通过，6.776秒；v1协议显式ComputeV1，未知协议拒绝，未标注null保留 |
| 删除最后窄修后的真实PG | 3项通过，12.074秒：正常批次预览/级联、损坏私文JSON不阻断删除且使旧token失效、100批×50案例达到合法上限仍可删除 |
| 100×50容量用例 | 真实Issue创建100批/5000case，第101批触owner cap；预览按100个批次列影响，完整case-set hash仍绑定每题；取消1批使旧token stale，新预览Apply清除全部5000case。无Native/OV执行，无evaluation预算，已有projection预算保留 |
| 纯domain / transport / service / HTTP / DI / task guard | race通过；包括拷贝permit并发单次、准确HTTP body/headers、错误不重试、未知/ForeignRef/重复/NaN/Inf拒绝、同步发送前检查、监视取消/Shutdown、队列仅UUID及通用检查器隐藏 |
| 前端最终全部Career | 621通过，0失败/跳过，7.470秒；完整type-check与production build通过，37.71秒（有既有chunk提示） |
| 其他 | 受影响Go vet/gofmt/diff-check、API构建通过；最终业务窄修不改变前端wire或查询内容 |

测试DSN由私有环境注入，不在命令行展示凭据。Native-tag夹具使用真实扩展，绝不安装fake score/operator；未预装的维护测试库只在测试外层事务启用扩展，最终独立核对原事务终止、临时对象消失及扩展恢复原状。每次使用独立backend，避免反复回滚扩展安装后复用已加载的扩展状态。

机器结果见 [evaluation-live-results.json](evidence/evaluation-live-results.json)。

## 验证中发现并修正

- Gorm Scan会初始化整个目标struct，曾清空未返回列中的schema名。现独立扫描catalog元数据，再复制OID/filenode，严格schema/hash/扩展校验不变。
- 新第4个发送budget backstop影响历史160“三条发送”测试；保留历史断言，先安全回滚空172层再验证，不把旧期望直接改成新数量。
- prepared报告最初的provenance会暗示已执行，改为中性server_execution_record；实际执行状态与耗时单独证明。
- v1指标显式版本化，未来默认公式升级不能静默改变旧运行。
- 删除预览不反序列化私文JSON，使用SQL内hash；达到100×50合法容量时按整批展示、全case聚合hash，不放宽全局4096上限，不清预算换删除资格。
- 初期扩展安装search_path、Raw/Row测试钩子和超时连接回滚夹具问题均保留失败记录，修正后实际复验；不将中途失败/跳过算作通过。

## 未完成及限制

缺少真实脱敏人工标注集、真实供应商质量、OV可信模型指纹、相同回答模型/参数下的引用回答与人工支持性、完整故障/规模/移动矩阵、保留/完整备份恢复与最终Docker/成本验收。Native本轮为BM25，不冒称完成记忆vector/hybrid同模型比较。未知/在途断线的单次性另有受控传输与真实PG测试；本轮实际OV正常运行和实际Redis排队/重启/取消通过，不把受控故障端点称为真实OV故障。

此前macOS原生解析子进程RLIMIT_AS限制的额外回归未在本轮重跑/宣称修复。远端CI按具体PR head核对，本地通过不代表CI通过。代码作为Draft保存，不代表合入main或生产上线。

## 浏览器画面

![真实两臂原始排名与耗时](evidence/evaluation-live/02-real-two-arm-results.png)

[完整未勾选披露](evidence/evaluation-live/01-unchecked-batch-disclosure.png) · [全案例结果](evidence/evaluation-live/03-full-batch-results.png) · [成功空排名](evidence/evaluation-live/04-successful-empty-ranking.png)
