# 发版前全栈巡检与验收记录

2026 年 12 月 19 日。基于 `b0bc575`（`origin/main`），完成了后端、前端、浏览器扩展、Docker 打包、CI 与文档的全量审计、修复与端到端实测验证。所有验证均使用隔离本地数据卷与合成测试账号，未调用外部付费模型 API，未触碰公网生产环境。

## 本轮修复摘要

- **Docker 与运行时打包**：修复 `.dockerignore` 漏掉 `web/public/notice-worker.js` 与 `web/public/offline/**` 导致容器内 Web Push Worker 与离线经历页回退为 SPA 的高危问题；补齐 `deploy/career.Dockerfile` 的 `CAREER_PRIVATE_DOCREADER_OCR=true`（对齐 `v3` 协议）、`compose.yaml` 的 `CUSTOM_PROVIDER_ALLOW_PRIVATE_NETWORK` 透传、Dockerfile 健康检查一致性与 `.env.example` 全量运行变量。
- **后端安全与可靠性**：补齐 `/api/auth/*` 跨站 `Origin` 校验与登出服务端会话吊销；为 `applications` 引入按账号隔离的 `request_key`（解决跨租户 `clientId` UUID 冲突并保持 CSV 幂等）；修复 `startCatalogSync` 停机等待、`finishTask` 保留已计费 `usage` 及最新流式输出/引用、事务 `ROLLBACK` 异常连接释放、`PATCH /api/opportunities/searches/:id` 幂等返回、截止当天与次日提醒 ID 分离、收藏更新提醒 ID 稳定、删除岗位文档前解绑遗留改写任务、`correctedTextDocx` 换行与非法 XML 字符校验、0 字节文件与空白标题拦截、`provider-transport.ts` 默认 `APP_ORIGIN` 回退及空库独立执行 `npm run jobs:migrate`。
- **前端、离线页与扩展**：修复 `ApiKeysPage` 未保存状态下登出/会话失效卡死在启动加载态的问题、`ApplicationSubmission` 版本失配后「重新读取」死循环、`VoicePractice.stop()` 提前释放音视频流、`ApplicationsPage` 残留 `action` 意图、离线 SW 未匹配 `/offline/` 目录 URL、`PrepareApplication` 嵌套控件 `<label>`、网申扩展毕业日期格式匹配与 `<select>` 变更事件、非 HTTPS 局域网缺少 `crypto.subtle` 的中文提示、若干低危响应式/编码/清理问题，以及单测中 `Vue Router` 警告。

## 实测验证结果

| 验证项 | 实测结果 |
| --- | --- |
| 类型检查与前端构建 | Node `v24.24.0`，`npm run build`、`tsc --noEmit -p server/tsconfig.runtime.json` 及 Python 语法检查全部通过。 |
| 单元测试（含 PDF 文本回归） | 配合 `pypdf 7.4.1` 运行 `npm test`：**216 通过 / 0 失败 / 0 跳过**，`[Vue Router warn]` 为 0。 |
| 多实例 PostgreSQL 集成测试 | `node --import tsx --test server/test/multi-instance.integration.ts`：**9 通过 / 0 失败**（含空库独立迁移、跨租户 `clientId` 隔离、重复订阅、收藏提醒稳定性、失败任务保留进度与用量、遗留改写任务解绑）。 |
| 离线 Docker PDF OCR | 使用新构建的 `reader` 镜像在 `--network none` 隔离容器运行 `PrivateOCRTest`：1/1 通过（9.4s，覆盖原生文字、损坏 ToUnicode 字体与扫描图三页合成 PDF）。 |
| 本地五服务栈与冒烟 | `python3 scripts/local.py up` 全部五服务（`postgres`、`redis`、`rag`、`reader`、`web`）`running healthy`（`http://127.0.0.1:16200`）。`.github/scripts/local-stack-smoke.py` 全部通过，逐字节校验 `/notice-worker.js` 与 `/offline/*`、公开 `.ics` 日历订阅、DOCX 解析与版本、多账号隔离及停机重启持久化。 |
| 公开岗位同步 | 本机同步 `stapply-jd`（1,206 条）、`hmgroup`（10 条）、`duolingo`（7 条），国内目录共计 **1,223 条**可用岗位（`interikea` 因本机网络 DNS 命中保留地址被 SSRF 防护策略按预期拦截）。 |
| 真实浏览器端到端验收 | 在内置浏览器验证桌面（1440×900）与移动（390×844）视图：注册新账号、粘贴合成简历、私有混合检索 `K8s` 命中 `Kubernetes`、`PrepareApplication` 单个 `<label>` 结构、按简历证据推荐排序、保存/订阅搜索与收藏、创建当天截止投递并在顶栏「求职提醒」出现「今天截止」未读项、访问 `/offline/` 目录加载独立离线经历页、`/interview` 语音视频面板、脏表单下 `ApiKeysPage` 登出正常回到 `/login`。桌面与移动横向溢出均为 `false`，浏览器控制台错误为 0。 |
| 独立 Web/API 发布包 | `python3 scripts/pack-runtime.py` 生成 34 MiB 归档，校验包含 `dist/web/notice-worker.js`、`dist/web/offline/*`、全部 `001`–`007` SQL 迁移、字体、行政区划数据与编译产物。 |

## 发版与公网部署待办（需仓库维护者执行）

1. **推送代码并确认 CI 全绿**：将 `main` 推送至远端，确认 GitHub Actions `Validate` 工作流绿灯；必要时手动触发 `local-stack` 夜间任务做一次云端 Linux 冷启动与冷备恢复演练。
2. **发布多架构 GHCR 镜像**：在 GitHub Actions 手动触发 **Publish local stack images**，确认 `ghcr.io/<owner>/next-chapter-{web,rag,reader}:<sha>` 镜像可见性与 `amd64`/`arm64` 清单正常。
3. **可选版本标记**：根据发布计划更新 `package.json` 版本号与 `CHANGELOG.md` 日期并打 Git Tag（如 `v0.2.0` 或 `v1.0.0`）。
4. **目标服务器上线**：如使用独立部署包，按 [2026-12-13 升级说明](2026-12-13-workflows.md#升级现有部署) 备份旧库、排空进行中任务、解压运行 `npm ci --omit=dev` 并配置 HTTPS `APP_ORIGIN`、`WEB_PUSH_INSTALLATION` 及加密主密钥后切流；如使用真实外部模型与网申扩展，再按需补充 OpenAI/Anthropic 实测与真实招聘站表单手测。
