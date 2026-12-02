# 初始 30 天路线：本地流程验收

本次属于十模块目标的第 6 项增量。基于 Draft #39 的 `4230ff08851dcead959e98b8a4c6a3b182f7da15`，设计提交 `88f66d5e8`。**所有资料、输出和账号均为 SYNTHETIC，本机受控响应只证明协议和流程，不证明真实模型或学习效果。**

## 实现范围

此前必须先保存至少一个任务才能调用路线模型。现在沿用 `POST /roadmaps` 保存带不可变 `generation_seed` 的真实零任务目标草稿，再走独立披露、同意和提案流程。无需新建数据库、表或迁移。没有增加占位任务，也没有把生成成功作为保存成功。

固定依据为本人匹配要求或成功面试复盘维度；资源为用户选择的未验证 HTTPS 链接。旧 nil seed 的请求指纹、消息及协议保持兼容。新增状态和更新部署约束见 [契约](ROADMAP_GENERATION_CONTRACT.md)。

原始文件版本变更即使未改人工审阅修订，也会使 seed 路线的当前来源状态过期。创建和首次采纳必须使用当前来源；意向确认、在途继续和完成复用既有新鲜度门禁。已有任务的手工历史编辑保留原语义和提示。

## 实际环境

- 既有本机 PostgreSQL 17，既有研究验收数据库，版本 169 clean；未创建应用数据库、未跑新迁移。
- 新 API `127.0.0.1:18134`、Vite `16197`、既有 Redis `6415` 的 DB10。
- 独立默认关闭的路线生成配置仅允许专用原生模型目录项。它指向 `scripts/testdata/career_roadmap_provider.py` 的 loopback `18132`；只有合成 fixture key，没有供应商密钥。
- 旧同库 API18128 已停止，避免旧二进制读取零任务目标快照。其他共享研究库的旧实例此前已停止。不要用旧版本直接读这些新快照。
- 复用实际 DOCX 原生提取结果，但创建独立人工审阅；另建合成 JD、确认有原文范围的要求和 unknown 材料匹配报告。没有改旧面试的结构修订。

## 原生 HTTP / JWT 流程

最终二进制完整通过 16 个指定场景，原生模型传输收到 2 次请求：

1. 零任务目标草稿创建、同键回执恢复；任务/事件/进度均为空，无模型发送。
2. 跨用户读取和引用他人材料均 404；无 seed 的空计划、空草稿打卡和再排程拒绝。
3. 意向只披露不发送，未选同意拒绝，跨用户同意拒绝。
4. 明确确认生成 6 个带依赖的任务，覆盖窗口第 1/7/13/19/25/30 天，空余日期休息或自主巩固。消息 SHA 与最终披露精确相同；同键确认只恢复原运行。
5. 生成后服务器仍为修订 1、零任务；明确 PUT 才到修订 2。
6. 自报完成首任务后修订 3，再独立披露/授权调整未打卡任务；提案不自动写入。明确保存到修订 4，完成任务、checkins、task_progress 与调整前精确一致。
7. 修订 1 的空草稿与修订 2 的初始任务历史保持不变。

受控提供方总共收到 **4** 次：完整 API 验收 2 次、最终浏览器 1 次、早期 harness 中断 1 次。早期 harness 错把路线同步确认的 HTTP200 当成面试的 HTTP202，已产生一次响应；修正 harness 后在最终二进制完整重验，没有改 HTTP 契约或把中断算通过。API 刚重启尚未监听时另一次连接被拒，未产生请求；确认实际监听后再运行完整场景。

## 真实登录浏览器

1. 点击独立目标草稿入口，填写自述目标、时区、日期、每日预算；不预填任务。[表单](evidence/initial-roadmap/01-goal-draft-form.png)
2. 读取本人匹配报告，选中 unknown 材料项，明确确认关联、明确保存。显示修订 1、无任务/进度，不能打卡或再排程，提供方计数不增加。[保存目标](evidence/initial-roadmap/02-goal-draft-saved.png)
3. 明确读取最新版本，选择部署允许的模型，显示完整最终 system/user 消息和 loopback 目的地。发送 checkbox 初始未选。[完整披露](evidence/initial-roadmap/03-initial-disclosure.png)
4. 明确同意只发送一次，实际接收端消息 SHA 精确等于浏览器 DOM 披露。此时服务器仍为修订 1、无任务。[提案尚未保存](evidence/initial-roadmap/04-proposal-not-saved.png)
5. 点击载入可编辑草稿，再勾选保存确认，明确保存为修订 2；刷新页面重新选择，仍有 6 项任务、0 项完成，seed 未变。保存内容 SHA 精确等于提供方提案 SHA。[持久化全页](evidence/initial-roadmap/05-saved-initial-roadmap.png)、[概览](evidence/initial-roadmap/06-saved-overview.png)

最终前端编辑期间曾因 Vite HMR 重置尚未保存的合成表单；冻结源文件后重新填写并完成上述流程，未把重置前的尝试当作已保存。采纳后旧生成输出因基准修订改变而返回 409，符合既有新鲜度规则；审计使用实际接收端提案 SHA 与保存内容比对，没有为审计重发模型。

## 自动检查

| 检查 | 实际结果 |
|---|---|
| 全 Career 仓储，真实 PostgreSQL，顺序执行 | 265 顶层 PASS，0 失败/跳过，208.028s |
| 路线仓储 `-race`，真实 PostgreSQL | 26 顶层 PASS，0 失败/跳过，42.952s |
| `careerroadmap` + `careerroadmapmodel` 完整 `-race` | 29 顶层 PASS，0 失败/跳过；旧 nil payload/protocol golden 不变 |
| 路线 handler/service/router/container | 15 顶层 PASS，0 失败/跳过 |
| 前端相关测试 | 56 PASS，0 失败/跳过 |
| 完整前端 type-check / 生产 build | 通过；7087 modules / 41.30s，既有大 chunk 提示 |
| 受影响 Go vet / gofmt / diff-check / API build | 通过；Go linker 既有 duplicate `-lc++` 提示 |
| 提供方 Python AST | 通过；无新增运行依赖 |

最早仓储测试曾把既有零任务 nil seed 的 `Limit` 误断言为 `Invalid`，修正测试断言后最终完整回归通过；生产错误语义未变。维护 postgres 中临时 `career_extract_%` schema 剩余 0。机器结果见 [initial-roadmap-results.json](evidence/initial-roadmap-results.json)。

## 尚未完成

真实供应商路线质量、资源有效性、更多浏览器取消/断网/身份切换、响应式/键盘、繁忙恢复/容器部署和全产品验收仍未完成。资源没有抓取或核验；空余日不是暗中完成。不能据此将第 6 项或全十模块目标标为完成。
