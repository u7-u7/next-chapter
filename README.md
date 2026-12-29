# 下一程 Next Chapter

下一程是可自托管的中文求职助手。搜索国内岗位、整理简历、改写和练习面试都在同一工作区进行。模型调用使用每位用户自己的 API Key。

[架构与数据边界](docs/ARCHITECTURE.md) · [API 说明](docs/API.md) · [备份与恢复](docs/LOCAL_OPERATIONS.md)

在「求职管理表 → 日历」生成私人订阅链接，改期会在日历客户端刷新后同步。在「经历与匹配 → 经历素材库」启用离线编辑并收藏离线页，联网后手动同步。升级已有部署前，请先查看[多实例升级与验收](docs/ARCHITECTURE.md#升级与验收)。

## 克隆并在本机启动

准备 Git、Python 3.9+ 和已启动的 Docker（含 Compose），在终端执行：

```sh
git clone https://github.com/u7-u7/next-chapter.git
cd next-chapter
python3 scripts/local.py up
```

服务健康后，打开终端打印的地址注册账号。默认是 [本地工作区](http://127.0.0.1:16200)，首次安装遇到端口占用时会选下一个空闲端口。首次启动需要下载公共依赖并编译镜像，后续启动复用构建缓存。项目已包含匹配的后端源码，启动前无需填写模型 Key。

可以直接告诉 AI：「请读根目录 AGENTS.md，在我的电脑上启动下一程，检查所有服务健康后告诉我访问地址。」[完整启动指南、可选岗位导入与排错](AGENTS.md)

![独立求职工作台](docs/assets/home-desktop.png)

界面约定见 [DESIGN.md](DESIGN.md)，[桌面 Key 页](docs/assets/keys-desktop.png)和[手机 Key 页](docs/assets/keys-mobile.png)可直接查看。

## 简历解析、检索和面试

- [扫描件识别](docs/OCR.md) 在本地处理扫描 PDF 和部分字体映射异常的页面。识别后请对照原件检查数字、姓名和排版顺序。
- [私有检索](docs/SEARCH.md) 默认混合关键词和稀疏向量，支持部分中英术语和别名，例如输入 K8s 查找 Kubernetes。也可以单独选择关键词或向量。
- 在「模拟面试 → 语音与视频面试」启用本机朗读、实时听写或视频回答。支持的浏览器可以在读完问题后自动开启麦克风，答完后逐轮核对文字再发送。录制每轮最多 3 分钟，可在本页回放。收起、切到后台、发送或离开时清除录制内容，已听写的文字保留在回答框。模型不会收到音视频。中文朗读和听写需要本机语音包，缺少时可手动输入。

## 网申填写助手

[Chrome / Edge 网申填写助手](browser-extension/README.md)为可选扩展。在原简历、历史版本、排版编辑器或实际投出稿中打开「准备网申字段」，核对后复制选中项。到目标网站打开扩展，核对域名和候选值后逐项填写。只处理空白的普通字段，最终投递由你在招聘网站完成。查看 [Lever、Greenhouse、飞书招聘与北森适配范围](docs/FORMS.md)。

## 用一分钟体验求职流程

1. 注册后从首页打开「体验示例匹配」，看看简历里有哪些证据。示例不写入你的工作区。
2. 在「我的简历」上传文件或粘贴文字，再把岗位要求放入「目标岗位」。在「经历与匹配」逐项对照原文，按需要补充个人项目素材。也可比较两份简历或同一份简历的不同版本。
3. 在「求职管理表」记录投递时间和实际版本，可选原简历、批准稿、排版草稿或站外投递。确认时会保留当时的文本，之后修改草稿不影响投递快照。要保留完全相同的文件，可手动附上不超过 1 MiB 的原 PDF。
4. 从首页安排进入记录，查看投出稿、练习面试、填写真实面试复盘，或把日历导入自己的日程应用。模拟练习与真实面试进度分开记录。

以上操作中，只有使用模型才需要个人 Key。发送前可查看将发送的资料、历史问答、文字与字数，选择遮盖常见联系方式。对话与模拟面试可选择节选或全文，简历改写发送全文。规则遮盖和改写差异提示都可能遗漏，请自行核对。旧版混有附件全文的会话保留只读。

[岗位证据对照](docs/assets/evidence-desktop.png) · [手机投递记录](docs/assets/submission-mobile.png) · [升级与验收记录](docs/acceptance/2026-12-13-workflows.md) · [冷备恢复与预构建镜像](docs/LOCAL_OPERATIONS.md)

## 当前功能

- 独立登录和注册，每个账号拥有自己的资料空间。
- 岗位大全只收录工作地点可归入中国的岗位。可直接选常用城市，也可搜索其他城市、按校招/实习/社招和企业来源筛选。加入后可进入个人目标岗位与待投递记录。
- PDF / DOCX 简历和岗位附件、文字 JD、个人资料检索。可以查看历史版本、下载对应原件、校正解析文字或重试解析。
- 工作台可以找回改写、问答和面试任务。求职对话可以回看引用原文，模拟面试支持多轮回答和复盘。
- 按简历和岗位生成建议，对照任务当时的原文，逐项采用或保留、手动编辑并保存批准稿。旧稿可继续排版，并导出 PDF、DOCX 或 Markdown。
- 求职管理表。手动收集机会，或从岗位大全加入。收集表记录招聘条件、链接和截止日期，进度表记录从投递、笔试到各轮面试的时间。表格、日历和看板共用同一份私人记录，可关联个人目标岗位或上传 PDF/DOCX 岗位说明。 [收集表](docs/assets/application-collection-desktop.png) · [进度表](docs/assets/application-tracker-desktop.png) · [手机日程](docs/assets/application-agenda-mobile.png)
- 可从飞书或 Excel 导出的 CSV 导入管理表，预览和映射列后确认。可导出全表或完整筛选结果，同一编号重试会跳过已有记录。
- 简历模板库：114 个 CodeCV 目录参考方向、10 套原创版式，搜索/筛选/预览/编辑，可载入个人简历或批准稿，保存私人排版草稿并导出 PDF、Word、Markdown。
- 独立 API Key 页：提供 DeepSeek、OpenAI、Anthropic 和智谱 GLM 模板，支持连接测试和失败诊断。可自定义名称、地址、协议、Key 和模型，同一厂商可保存多个连接。
- 主动获取模型或手填 ID，复制公开配置、个人 Key 保存/替换/删除、连接测试；默认模型与每日请求上限单独保存。
- 真实任务输出、取消、历史恢复、重复提交幂等和私有引用。

DeepSeek 已使用真实个人 Key 验证。其他预设接入 Pi SDK，但尚未使用真实供应商 Key 验收。岗位同步限于已注册的开放快照和雇主公开招聘来源；BOSS 登录采集、任意招聘站批量抓取、自动提交网申未开启。

## 添加自己的模型服务

进入 API Key 设置，点击“添加服务商”，选择官方模板或“自定义连接”，再填写名称、Base URL、协议、个人 Key 和模型。支持 OpenAI Chat Completions、OpenAI Responses、Anthropic Messages。预设只是填写起点，复制配置不会带出旧 Key。

模型 ID 可以手填，也可主动获取目录，按名称或 ID 搜索后加入连接。每条连接最多选 32 个模型。保存连接不测试、不自动切换默认；在下方明确选择默认连接和模型后再使用。Key 可稍后补充；清除 Key 保留连接配置，删除连接则同时删除配置和 Key。修改已有连接的目标或协议，需要重新填写 Key。

[桌面配置表单](docs/assets/custom-provider-desktop.png) · [手机配置表单](docs/assets/custom-provider-mobile.png)。交互参考 [CC Switch 添加供应商](https://github.com/farion1231/cc-switch/blob/main/docs/user-manual/zh/2-providers/2.1-add.md)，实现与数据由本项目独立维护。

公网地址默认要求 HTTPS。本机开发仅当 APP_ORIGIN 和监听 HOST 都为本机时允许回环 HTTP；需要自托管内网网关时可由部署者设置 `CUSTOM_PROVIDER_ALLOW_PRIVATE_NETWORK=true`，公网 HTTP 与云元数据地址仍会拒绝。地址、DNS 和跳转校验在服务端执行。

## 架构

```mermaid
flowchart LR
  Web[独立 Vue Web] --> BFF[Node.js TypeScript BFF]
  BFF --> PG[PostgreSQL job_assistant schema]
  Sources[注册的岗位快照与官网来源] --> Sync[手动或定时同步]
  Sync --> PG
  BFF --> Pi[Pi Agent Core 与 Pi AI]
  Pi --> Model[当前用户选择的模型服务]
  BFF --> RAG[WeKnora Career 私有资料与 RAG API]
  Pi --> Tool[只读 search_materials 工具]
  Tool --> RAG
```

前端为 Vue 3、TypeScript、Vite；后端为 Fastify、TypeScript；Pi 使用当前维护的 `@earendil-works/pi-agent-core` / `@earendil-works/pi-ai`。业务元数据和公共岗位目录放在 PostgreSQL 的独立 `job_assistant` schema，不修改 RAG 的表，也不另建第二个数据库。

## 宿主机开发（可选）

容器快速启动见上方。开发 Web/BFF 需要 Node.js 24+、PostgreSQL 与兼容的 Career API。本仓库在 [vendor/weknora-career](vendor/weknora-career) 中提供对应源码。已有后端接入、原生启动及私有 reader 配置见 [RAG_SETUP.md](docs/RAG_SETUP.md)。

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

开发机可以连接已有兼容服务，也可以从仓内源码构建原生后端。见[原生开发步骤](docs/RAG_SETUP.md)。

## 岗位目录准备与同步

第一次使用请看[岗位大全使用指南](docs/JOBS.md)，从同步 16 个来源、按城市和简历找岗位，到收藏、订阅和管理截止日期。

应用启动会在现有数据库的 `job_assistant` 中初始化岗位目录三表，并在首次升级时归一已有岗位的国内工作地点。个人项目使用本地数据库流程，不依赖公司工具。已有应用基础表初始化后，也可用命令单独执行岗位迁移：

```sh
npm run jobs:migrate
npm run jobs:sync -- --source stapply-jd
npm run jobs:sync -- --all
npm run jobs:sync -- --status
```

默认手动同步。国内岗位目录已扩展到 16 个公开来源，涵盖开放快照、腾讯招聘、Apple、Google、游戏、零售和制造业等渠道。[来源说明与限制](docs/SOURCES.md)列出了新增的 8 个来源及其核验结果。可重复传入 `--source` 选择多个来源。公开数据导入无需个人 Key，失败时保留上次的目录。

默认手动同步。运行 `python3 scripts/local.py up --daily-jobs` 可每天更新京东、Riot Games、Duolingo 和 H&M。需要每天更新全部 16 个来源时使用 `--daily-jobs-all`，下载量较大。启动器会记住选择，`--no-daily-jobs` 可关闭。服务需保持运行。

自定义部署可显式设置 `JOB_SYNC_HOURS=24 JOB_SYNC_SOURCES=stapply-jd,hmgroup`，或使用 `JOB_SYNC_SOURCES=all`。环境变量优先。间隔为 1–720 小时，0 关闭。已开启定时同步时，失败或不完整的来源会在正常间隔和 6 小时两者中较短的间隔后再试。成功来源保持原间隔。

### 从推荐到提醒

1. 打开「岗位大全 → 按简历推荐」，选择简历和侧重方向。查看匹配理由、经验差距和需要核实的要求。可选本页前 3 个岗位预填到求职助手，核对后决定是否调用个人模型。详见[推荐原理与范围](docs/RECOMMEND.md)。
2. 退出推荐，按城市、方向等条件搜索，点「保存并订阅当前搜索」。每人最多 10 组，也可以收藏具体岗位。
3. 点顶栏铃铛，查看新岗位、收藏变更、笔试面试、待跟进和截止提醒。在提醒设置中调整提前量和时区，也可主动开启本机浏览器推送。详见[提醒与隐私](docs/NOTICES.md)。

“岗位大全”是本站收录的来源快照，不是全网实时招聘库。页面分别展示上游快照、源采集和本站同步时间；旧采集数据会标为待核实，完整来源扫描缺席只标为本轮未发现，失败不等于岗位下线。岗位总数以本站 API 为准，字段缺失显示未注明，原站链接是列表入口时会明确提示。

加入会复制用户确认的 JD 版本到私人目标岗位，并创建手动跟进记录，不向招聘方投递。重复操作复用个人回执，公共岗位更新不覆盖已保存正文或投递阶段；处理中只读取进度，不自动重发。删除私人岗位后可重新确认当前版本导入；只删除投递记录时可明确点击重新记录，继续使用已有私人岗位。

公开快照的许可与来源见 [开源数据调研](docs/research/2026-12-02-open-job-sources.md) 和 [第三方说明](THIRD_PARTY_NOTICES.md)。数据存于本机数据库。中国目录的入库数、职绘链接样本与新版截图见[国内岗位目录验收](docs/acceptance/2026-12-02-china-catalog.md)。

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

构建结果位于 `dist/web`。执行 `npm start` 时，BFF 会同时提供已构建的 Web 和 SPA 路由。独立部署需配置 HTTPS、`APP_ORIGIN`，以及需要时的 `HOST` / `PORT`。使用 Compose 时，按 [HTTPS 部署与验收指南](docs/HTTPS.md) 设置 `--public-origin` 并配置反向代理。启动器会检查本机服务，正式开放前还需通过实际域名验证证书、登录和保存。

已上线页面的逐项验证见[工作区验收](docs/acceptance/2026-12-03-workspace.md)。真实文件与模板验证见 [真实简历验收](docs/acceptance/2026-12-01-real-resumes.md)，历史验证见 [ACCEPTANCE.md](docs/ACCEPTANCE.md)，HTTP 契约见 [API.md](docs/API.md)。

## 数据与 Key

个人 Key 使用 AES-256-GCM、随机 nonce 和账号/空间/服务商/修订绑定加密；接口不回显旧 Key。模型调用显式使用当前账号的 Key，没有站点 Key 回退。保存配置不调用模型，连接测试需用户主动触发。

浏览器使用 HttpOnly Cookie，并以账号空间标记绑定请求意图，防止旧页面草稿在账号变化后提交到另一个空间。原始资料、批准稿和模型建议分开保存；AI 输出不构成事实核验或录用概率。整理资料时可以先归档。彻底删除前会提示关联范围，可下载关联批准稿、排版草稿的 JSON。删除原件会撤销其检索资料并清理关联的会话、任务输出和稿件。独立的投递快照、表内正文、复盘和经历需另行清除。已下载或已送达供应商的副本无法收回。

本地的账号、岗位快照、简历与密钥保存在各自的安装环境中。下一程原创代码采用 [MIT 许可证](LICENSE)。随附的 Career 后端保留[上游许可](vendor/weknora-career/LICENSE)和[第三方声明](vendor/weknora-career/THIRD_PARTY_NOTICES.md)。字体、地名资料及岗位来源的许可范围见[第三方说明](THIRD_PARTY_NOTICES.md)。
