# 下一程 Next Chapter

独立维护的求职助手：整理简历与岗位、用自己的模型 Key 改写简历、练习面试、记录投递。界面采用暖奶油底、陶土橙和中文衬线标题。

Web 不依赖 WeKnora 前端。资料存储、解析和私有 RAG 通过外部 WeKnora Career API 提供，所有模型推理由 Pi SDK 执行。

![独立求职工作台](docs/assets/home-desktop.png)

界面约定见 [DESIGN.md](DESIGN.md)，[桌面 Key 页](docs/assets/keys-desktop.png)和[手机 Key 页](docs/assets/keys-mobile.png)可直接查看。

## 当前功能

- 独立登录和注册，每个账号拥有自己的资料空间。
- 岗位大全：关键词、公司、地点、方向、招聘类型与来源筛选，分页浏览和来源时间说明；明确加入后关联个人目标岗位与待投递记录。
- PDF / DOCX 简历上传、JD 录入、原文查看和个人资料检索。
- 求职对话、文字模拟面试、多轮追问与复盘。
- 按简历和岗位生成建议，人工编辑确认后保存批准稿，导出 PDF、DOCX、Markdown。
- 投递看板和列表，手动记录公司、岗位、阶段、备注和下一步时间。
- 简历模板库：114 个 CodeCV 目录参考方向、10 套原创版式，搜索/筛选/预览/编辑，可载入个人简历或批准稿并导出 PDF、Word、Markdown。
- 独立 API Key 页：DeepSeek、OpenAI、Anthropic 模板；自定义名称、地址、协议、Key 和模型，同一厂商可保存多个连接。
- 主动获取模型或手填 ID，复制公开配置、个人 Key 保存/替换/删除、连接测试；默认模型与每日请求上限单独保存。
- 真实任务输出、取消、历史恢复、重复提交幂等和私有引用。

DeepSeek 已使用真实个人 Key 验证。其他预设接入 Pi SDK，但尚未使用真实供应商 Key 验收。当前 RAG 已接通私有关键词检索，向量/混合检索没有开启。岗位同步限于已注册的开放快照和腾讯公开招聘来源；BOSS 登录采集、任意招聘站批量抓取、自动网申、扫描件 OCR、异常字体编码修复与语音面试未开启。

## 添加自己的模型服务

进入 API Key 设置，点击“添加服务商”，选择官方模板或“自定义连接”，再填写名称、Base URL、协议、个人 Key 和模型。支持 OpenAI Chat Completions、OpenAI Responses、Anthropic Messages。预设只是填写起点，复制配置不会带出旧 Key。

模型 ID 可以手填，也可主动获取目录；目录接口不可用时仍能保存手填结果。保存连接不测试、不自动切换默认；在下方明确选择默认连接和模型后再使用。Key 可稍后补充；清除 Key 保留连接配置，删除连接则同时删除配置和 Key。修改已有连接的目标或协议，需要重新填写 Key。

[桌面配置表单](docs/assets/custom-provider-desktop.png) · [手机配置表单](docs/assets/custom-provider-mobile.png)。交互参考 [CC Switch 添加供应商](https://github.com/farion1231/cc-switch/blob/main/docs/user-manual/zh/2-providers/2.1-add.md)，实现与数据由本项目独立维护。

公网地址默认要求 HTTPS。本机开发仅当 APP_ORIGIN 和监听 HOST 都为本机时允许回环 HTTP；需要自托管内网网关时可由部署者设置 `CUSTOM_PROVIDER_ALLOW_PRIVATE_NETWORK=true`，公网 HTTP 与云元数据地址仍会拒绝。地址、DNS 和跳转校验在服务端执行。

## 架构

```mermaid
flowchart LR
  Web[独立 Vue Web] --> BFF[Node.js TypeScript BFF]
  BFF --> PG[PostgreSQL job_assistant schema]
  Sources[注册的岗位快照与官网来源] --> Sync[手动岗位同步]
  Sync --> PG
  BFF --> Pi[Pi Agent Core 与 Pi AI]
  Pi --> Model[当前用户选择的模型服务]
  BFF --> RAG[WeKnora Career 私有资料与 RAG API]
  Pi --> Tool[只读 search_materials 工具]
  Tool --> RAG
```

前端为 Vue 3、TypeScript、Vite；后端为 Fastify、TypeScript；Pi 使用当前维护的 `@earendil-works/pi-agent-core` / `@earendil-works/pi-ai`。业务元数据和公共岗位目录放在 PostgreSQL 的独立 `job_assistant` schema，不修改 RAG 的表，也不另建第二个数据库。

## 本地运行

需要 Node.js 24+、PostgreSQL，以及具备 Career 私有 API 的 RAG 服务。当前适配的外部后端基线和可选本地启动方法见 [RAG_SETUP.md](docs/RAG_SETUP.md)；不能直接换成任意上游 WeKnora 版本。

```sh
npm ci
cp .env.example .env
chmod 600 .env
openssl rand -hex 32
```

将生成的十六进制值填入 `APP_ENCRYPTION_KEY`，并配置 `DATABASE_URL`、`RAG_BASE_URL`。数据库连接需要创建 `job_assistant` schema 的权限；启动时仅初始化该 schema 下的业务表。保持加密主密钥稳定，否则已保存的个人 Key 无法解密。

```sh
# 终端一：应用 API
npm run dev

# 终端二：Web
npm run dev:web
```

打开 [本地 Web](http://127.0.0.1:16200)。API 默认监听 `127.0.0.1:18100`，Web 通过同源代理访问 `/api`。注册登录后即可浏览岗位大全、整理个人资料，无需模型 Key。使用 AI 时再到 API Key 页连接自己的模型；开启资料发送许可后，每次生成仍需确认选中的资料。

已有兼容 RAG 服务时，无需运行本项目的 RAG 启动器。需要隔离开发后端时，按 [外部依赖准备说明](docs/RAG_SETUP.md) 准备源码、Go、Redis 和 Python reader，再运行 `npm run rag:local`。该流程未在全新机器上完整验收，不能当作无依赖的一键安装器。

## 岗位目录准备与同步

应用启动会在现有数据库的 `job_assistant` 中幂等初始化 `opportunity_sources`、`opportunities`、`opportunity_bookmarks` 三张表。个人项目使用本地数据库流程，不依赖公司工具。已有应用基础表初始化后，也可用命令单独执行岗位迁移：

```sh
npm run jobs:migrate
npm run jobs:sync -- --source stapply-jd
npm run jobs:sync -- --all
npm run jobs:sync -- --status
```

同步目前由维护者手动运行，没有自动定时任务，也没有面向普通 Web 用户的同步入口。可选来源为 `stapply-feishu`、`stapply-jd`、`stapply-bytedance`、`stapply-beisen-legacy`、`tencent`；可重复传入 `--source` 选择多个，或用 `--all` 同步全部注册来源。快照按 manifest 检查字段、大小和 SHA-256，不下载上游全量岗位文件；同步和状态查询均不调用模型。

“岗位大全”是本站收录的来源快照，不是全网实时招聘库。页面分别展示上游快照、源采集和本站同步时间；旧采集数据会标为待核实，完整来源扫描缺席只标为本轮未发现，失败不等于岗位下线。岗位总数以本站 API 为准，字段缺失显示未注明，原站链接是列表入口时会明确提示。

加入会复制用户确认的 JD 版本到私人目标岗位，并创建手动跟进记录，不向招聘方投递。重复操作复用个人回执，公共岗位更新不覆盖已保存正文或投递阶段；处理中只读取进度，不自动重发。删除私人岗位后可重新确认当前版本导入；只删除投递记录时可明确点击重新记录，继续使用已有私人岗位。

公开快照的许可与来源见 [开源数据调研](docs/research/2026-12-02-open-job-sources.md) 和 [第三方说明](THIRD_PARTY_NOTICES.md)。数据存于本机数据库，不随源码仓库分发；实际入库和截图见 [岗位大全验收](docs/acceptance/2026-12-02-opportunities.md)。

## 本地开发 Key

`.env` 中的 `DEEPSEEK_API_KEY` 只用于显式的本机账号初始化，绝不作为所有用户的默认 Key。正常用户直接在页面填写自己的 Key。

如需为已有的本机开发账号导入 `.env` Key，准备一个权限为 `0600` 的 JSON 文件，包含该账号的 `email` 与 `password`：

```sh
npm run bootstrap:local -- /absolute/path/to/account.private.json
```

该命令先真实登录，再将 Key 加密存入这个账号。已有个人配置或停用决定会保留，不自动覆盖，也不调用模型。不要把账号文件放进 Git。

## 构建与验证

```sh
npm run build
npm test
```

PDF 文本映射回归需要 Python 的 `pypdf`。可用 `PDF_VALIDATION_PYTHON=/path/to/python npm test` 指定已安装它的解释器；缺少时只有该项会标记跳过，不能算通过。GitHub CI 会安装所需验证依赖。

构建结果位于 `dist/web`。执行 `npm start` 时，BFF 会同时提供已构建的 Web 和 SPA 路由。远程部署需配置 HTTPS、`APP_ORIGIN`，以及需要时的 `HOST` / `PORT`；本项目当前仅完成本地部署验证。

最新真实文件与模板验证见 [真实简历验收](docs/acceptance/2026-12-01-real-resumes.md)，历史验证见 [ACCEPTANCE.md](docs/ACCEPTANCE.md)，HTTP 契约见 [API.md](docs/API.md)。

## 数据与 Key

个人 Key 使用 AES-256-GCM、随机 nonce 和账号/空间/服务商/修订绑定加密；接口不回显旧 Key。模型调用显式使用当前账号的 Key，没有站点 Key 回退。保存配置不调用模型，连接测试需用户主动触发。

浏览器使用 HttpOnly Cookie，并以账号空间标记绑定请求意图，防止旧页面草稿在账号变化后提交到另一个空间。原始资料、批准稿和模型建议分开保存；AI 输出不构成事实核验或录用概率。删除原件会撤销其检索资料并清理关联的应用上下文，但不撤销已经下载或已送达供应商的副本。

本仓库不包含 `.env`、账号文件、运行数据或 RAG 后端完整源码。第三方许可和来源见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
