# 记忆评测目录增量验证 · 2026-11-06

继承 Draft #42；本次交付是任务 9 的共同证据来源基础，**没有实时 Native/OpenViking 执行，也没有人工标注质量结论**。设计见 [方案](../plans/2026-11-06-career-evaluation-memory-design.md)，协议见 [记忆目录契约](EVALUATION_MEMORY_CONTRACT.md)。

## 实际变更

评测增加独立 memory 来源，绑定整条已确认记忆的固定修订和服务端正文 hash；拒绝文档/范围混填、伪造正文和重复单元。旧文档的省略来源类型 JSON、指纹和幂等回执兼容。历史记忆版本不被新版覆盖，来源变化单独提示。目录引用只用于本地私有标注，不提供个性化或外发授权。

迁移 171 使用现有评测表和 owner 复合来源外键。保留全部历史依赖，删除记忆及上游来源时清理整套评测历史与观测，写入键墓碑不能复活。删除影响预览纳入记忆依赖，新增观测/修订使旧预览失效。有记忆或显式新来源协议历史时拒绝下行，不自动删除历史换回滚资格。

前端复用现有记忆分页和当前版本读取，已确认且来源未变时才可选择整条表述；默认案例仍为未标注。修复旧读取迟到覆盖新写入回执、来源切换保留旧预览，以及失败后成功刷新仍残留错误提示的问题。

## 已执行验证

| 验证 | 实际结果 |
|---|---|
| 仓储真实 PostgreSQL 全部 `^TestCareer`，`-race -p 1 -count=1 -v` | 282 个顶层通过，0 失败/跳过，238.849 秒 |
| 评测仓储定向 `^TestCareerEvaluation` | 首轮 19 顶层通过，14.735 秒；额外真实 pre171 回执升级与显式 document 降级保护 2 项通过，2.438 秒；最终全部 Career 已包含这些用例 |
| 纯评测 domain | 全量 race 通过；family 严格校验、重复单位、旧 JSON 完整字节与新记忆 wire 有回归 |
| handler/service/container 评测定向 race | 通过；HTTP 记忆/doc 字段互斥，包括 null/0/伪造 basis 等拒绝路径 |
| 静态与构建 | 受影响 types/domain/repository/handler/service/container vet、gofmt、diff-check 和 API 编译通过 |
| Career 前端最终全部测试 | 601 通过，0 失败/跳过，6.763 秒 |
| 前端最终全量 type-check / production build | 通过；构建 23.93 秒，有现有 chunk 大小提示 |
| 真实本地认证 API | 同键恢复、跨 owner、整条 hash、混填/重复拒绝、来源变化、历史移除后的级联、旧预览失效及墓碑不复活均通过 |
| 浏览器 | 真实记忆选择→保存→读取固定 hash/全文→未尝试观测→null 指标报告→页面重载后再次读取通过。pending 记忆按钮禁用。未勾选人工相关性确认 |

本地应用数据库为既有研究验收库，170→171，dirty=false，外键及历史 memory 删除图已核对。迁移前备份归档目录可读；**未做整库恢复**。第一次沿用旧 170 辅助程序时，官方迁移日志与数据库元数据均确认已成功应用 171，但辅助程序随后返回非零；更新后的 171 验收程序再次通过官方迁移器核对 no-change。没有 force、dirty 恢复或重复应用 SQL。

机器结果：[evaluation-memory-results.json](evidence/evaluation-memory-results.json)。运行目录、凭据、私有日志和数据库备份不在仓库中。

## 失败和未验证范围

额外原生解析路由回归在当前 macOS Python 的 `resource.setrlimit(RLIMIT_AS)` 处抛出 `ValueError: current limit exceeds maximum limit`，健康能力为空，未走到文件链。第一次未正确提供测试 Python 环境变量的执行被跳过，随后正确变量执行得到上述失败；这两次均不计通过。没有为绕过它而放宽解析子进程资源限制。应用继续使用此前已有的独立 Docker 私有解析桥；本轮不据此新增声称完整解析回归通过。

未运行真实付费供应商，新增供应商请求为 0；本次没有新增实时检索运行，所有材料为明确的 SYNTHETIC 回归。未标注案例的宏平均分母为 0，P/R/MRR 保持 null。手工提供商标签和耗时始终未核实。

仍缺 Native 独立记忆语料适配、同集合/问题/授权条件的真实双路执行、人工相关性及引用支持标签和失败报告；真实模型质量、完整 Docker/备份恢复、全部十五路由最终验收亦未完成。远端 CI 以 PR 的具体 SHA 结果为准，本地通过不代表 CI 通过。

## 浏览器证据

![固定记忆修订、全文、hash 和未标注状态](evidence/evaluation-memory/02-fixed-memory-evidence.png)

![手工未尝试观测与空指标报告](evidence/evaluation-memory/03-unlabeled-manual-report.png)
