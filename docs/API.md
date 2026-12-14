# 下一程 API

独立 Web 与 Node.js BFF；WeKnora 仅通过服务端适配器提供认证、私有资料存储和 RAG，Pi SDK 是唯一 AI 调用层。浏览器不接触底层服务凭据或模型 Key 的旧值。

除文件下载、日历订阅和无正文响应外，接口直接返回 JSON 数据（不包 success/data）；错误为 `{error:{code,message}}`。除 `/api/auth/*` 和下方只读订阅源外，业务接口均需有效的同源 HttpOnly `chapter_session` Cookie 和当前账号的 `X-User-Scope: <tenantId>:<userId>`，标记只绑定请求意图，不能替代登录。客户端 fetch 使用 `credentials: include`；未登录返回 401，空间不匹配返回 409，写请求还校验 Origin。运行端口：Web 16200，BFF 18100。

`GET /health` 检查应用进程，`GET /ready` 额外检查 PostgreSQL 和资料服务，失败返回 503。这两个健康端点不需要登录。

## 私人日历

管理订阅需要正常登录和账号校验。每个账号最多保留一个有效链接。

- `GET /api/calendar/subscription` 返回 `{active}`，不返回原链接。
- `POST /api/calendar/subscription` 生成或轮换链接，返回一次 `{path}`。客户端使用本站来源拼接完整地址。
- `DELETE /api/calendar/subscription` 撤销链接，返回 204。
- `GET /api/calendar/feed/:token` 使用含 `.ics` 后缀的订阅地址，无需 Cookie。有效链接返回 `text/calendar`，无效或已撤销返回 404。请勿将完整地址写入日志。

## 认证

- GET /api/auth/me → `{user: User|null}`。
- POST /api/auth/login `{email,password}` → `{user}`。
- POST /api/auth/register `{name,email,password}` → `{user}`，注册后登录。
- POST /api/auth/logout → 204。

## 用户配置

- GET /api/settings → `Settings`，包含官方个人连接与当前用户的自定义连接；不返回 Key。
- POST /api/settings/providers `ProviderDefinition + {clientId,apiKey?}` → `Provider`；创建 `custom-UUID` 连接。同一个 clientId 与相同初始内容可幂等重试，内容变化或已有后续修订返回 409。
- PUT /api/settings/providers/:id/config `ProviderDefinition + {expectedRevision,apiKey?}` → `Provider`；仅自定义连接。Key 留空保留原值；已有 Key 时修改地址或协议必须提交新 Key。
- DELETE /api/settings/providers/:id/config `{expectedRevision}` → 204；删除自定义连接与 Key，保留修订墓碑，不自动更换默认连接。
- POST /api/settings/provider-models `{baseUrl,api,apiKey?,providerId?,expectedRevision?}` → `{models}`；主动读取模型目录。使用已保存 Key 时，连接、修订、地址及协议必须匹配；失败后仍可手填模型。
- PUT /api/settings/providers/:id `{expectedRevision,apiKey}` → `Provider`；保存/替换官方或自定义连接的 Key。保存不测试、不调用模型、不自动设为默认。
- DELETE /api/settings/providers/:id `{expectedRevision}` → `Provider`；清除 Key 并停用。自定义连接保留名称、地址、协议、模型配置。
- POST /api/settings/providers/:id/test `{modelId?,expectedRevision?}` → `{ok,modelId,message}`；主动触发少量真实模型请求，无资料正文。页面始终发送明确的模型和修订。
- PUT /api/settings/preferences `{expectedRevision,providerId,modelId,allowAi,dailyLimit}` → `Preferences`；单独选择默认连接和模型。

`ProviderDefinition` 为 `{name,baseUrl,api,models:[{id,name}],templateId?}`。协议支持 `openai-completions`、`openai-responses`、`anthropic-messages`；模型最多 32 个，ID 不可重复。Base URL 不带生成路径、凭据、查询参数或片段，实际请求地址由统一函数拼接并在页面预览。官方模板可复制公开配置，不复制 Key。

自定义配置与可选 Key 使用现有 credentials 表的版本化密文保存，兼容旧官方密文，不修改表结构。自定义请求默认只允许公网 HTTPS；开发回环与显式内网开关规则见 README。每次实际请求重新校验并固定 DNS 地址，不跟随跳转。

## 资料与检索

- GET /api/documents?kind=resume|job 返回 documents、archivedCount 和待清理编号 pending。默认读取常用资料，传 archived=1 查看归档。
- PUT /api/documents/:id/archive?kind=resume|job 接收 `{archived:boolean}`。归档不撤销已有的授权和历史关联。
- GET /api/documents/:id/impact?kind=resume|job 返回删除影响及摘要。GET /api/documents/:id/related-export?kind=resume|job 下载相关批准稿和排版草稿。
- POST /api/documents multipart 字段 file/title；PDF/DOCX 简历存储→解析→个人索引，返回 `RagDocument`。
- POST /api/jobs `{title,text,company?}` → `RagDocument`。
- POST /api/jobs/files 使用 multipart 字段 `file`、`title`、`company`（可选）、`requestKey`（UUID）。支持 10 MiB 以内的 PDF/DOCX，返回当前账号的岗位文档。同一上传重试应复用 requestKey。返回的 status 指示私有索引是否就绪。
- GET /api/jobs/:id/attachment 下载个人目标岗位的当前版本原件。需同一账号和空间，手工录入的纯文字岗位没有文件。上传的岗位在 `RagDocument.fileName` 中提供文件名。
- GET /api/documents/:id?kind=resume|job → `RagDocument`。
- GET /api/documents/:id/text?kind=resume|job → `{document,text,versionId}`。
- DELETE /api/documents/:id?kind=resume|job 提交最新 `{digest}`，资料或关联变化时返回 409，重新读取影响后再确认。成功返回 204。
- POST /api/rag/search `{query,documentIds?:string[],mode?}` → `{query,selections,hits:RagHit[],mode}`。支持 `keyword`、`vector` 和默认的 `hybrid`，返回实际模式。旧版后端回退到关键词，详见[检索说明](SEARCH.md)。最多 10,000 个编号，服务端每 20 份一组，合并保留前 20 条。省略编号时搜索未归档的就绪资料。

以下接口都带 `?kind=resume` 或 `?kind=job`。

- `POST /api/document-files` 创建文件资料，multipart 字段为 file、title、可选 company、requestKey 和 confirmIndex。新建纯文字岗位和粘贴简历用 `POST /api/document-text`，字段 title、text、requestKey、confirmIndex，岗位可选 company。粘贴简历生成 DOCX 后走常规解析。
- `GET /api/documents/:id/versions` 返回版本列表。`GET /api/documents/:id/versions/:versionId/text` 读取历史文字，可传 sha256 核对任务冻结的文本摘要。`GET /api/documents/:id/versions/:versionId/download` 下载相应版本的原始文件。手工录入的岗位返回按该版本字节数与摘要核对过的 UTF-8 TXT。
- `POST /api/documents/:id/versions` 上传新文件版本。`POST /api/documents/:id/text-versions` 将人工校正的简历写为新 DOCX，或将岗位正文存为新文字版本。两者均提交 title、expectedRevision、requestKey、confirmIndex，文字接口另传 text。
- `POST /api/documents/:id/reprocess` 提交 versionId、expectedRevision、requestKey、confirmIndex 和可选的 extractionRunId。写入时 requestKey 使用 UUID，confirmIndex 为 true。请求结果不明时复用同一个 requestKey。

每次资料操作由当前用户的底层认证执行，不借 owner token。上传表单应说明资料会建立仅个人可用的检索索引。

## 经历素材

- GET /api/experiences 返回本人 items，字段见 `shared/workspace.ts`。
- PUT /api/experiences/:id 接收除 id 外的完整经历字段。新增用 revision=0，更新传当前版本。DELETE 需要 `{revision}`，版本冲突返回 409。

## 岗位大全

这些接口均需上述登录与空间标记，但浏览、筛选、加入和重新记录投递都不需要模型 Key，不调用 AI。公共岗位内容共享，`bookmark` 只返回当前账号的私人回执；类型见 `shared/opportunities.ts`。

- GET /api/opportunities → `OpportunityPage`：`{items,total,page,pageSize}`。列表含摘要及本人回执，不含完整 JD。
- GET /api/opportunities/overview → `OpportunityOverview`：`{total,active,companies,saved,sources}`，统计范围为国内公共目录。每个来源的 total、active、companies 分别为其国内岗位数、来源仍列出数和去重公司名称数。saved 只统计本人在这个目录内的回执，包含未完成记录。
- GET /api/opportunities/filters → `OpportunityFilters`：companies/locations/categories/recruitmentTypes，每项为 `{value,count}`。locations 返回中文城市，同一岗位在同一城市只计一次。各项覆盖国内目录的全部状态，countries 保留为空数组以兼容旧客户端。
- GET /api/opportunities/:id → `OpportunityDetail`：含 description/requirements、来源与各类时间、当前账号的 bookmark。中国目录范围外的公开编号在查询和加入接口返回 404。会核对 ready 回执关联的私人岗位；确认私有岗位已删除或撤权后清理关联。重新解析期间返回 documentStatus，并保留投递记录。savedOnly 与首页的已加入数字按已完成且仍关联私有岗位的回执统计。
- POST /api/opportunities/:id/join `{expectedRevision}` → `OpportunityJoinResult`：`{bookmark,created}`。ready 返回 200，pending 返回 202；明确执行私人 JD 导入和待投递记录创建，不联系招聘方。
- POST /api/opportunities/:id/application `{expectedRevision}` → 同一结果结构，200。仅在私人岗位已就绪时，明确恢复被删除的投递记录；复用已有投递则 `created=false`，不重新导入 JD，不改变既有跟进阶段。

列表可用参数：`q`（最多 300 字符，搜索岗位名/公司/正文/任职要求）、`location`、`company`、`category`、`recruitmentType=social|campus|internship|unknown`、`sourceId`、`availability=open|active|unknown|missing|closed|all`、`savedOnly=true|false|1|0`、`page`、`pageSize`。默认 open / 第 1 页 / 每页 20 条，优先展示 active，含 unknown，收藏和已加入保留全部状态；page 为 1–100000，pageSize 为 1–100。除关键词、薪资、经验和学历外，分类、公司和地点等按返回字段精确筛选；非法或额外参数返回 422。所有 :id 均为 UUID。旧参数 `country` 不再切换目录范围。能唯一识别的旧城市拼写仍可筛选，如 `location=Shanghai`，此时列表另返回 `canonicalLocation: "上海"`。同等条件下按来源发布或更新的周倒序和稳定的岗位 ID 分页。

还支持 salary、experience、education 原文包含筛选，resumeId 按个人简历推荐，可选 focus 调整侧重方向，changedSince 时间过滤及 favoriteOnly 收藏过滤。推荐在本地计算，不调用模型。响应含 recommendation 候选统计，条目含分数、依据和待核实项。推荐模式总数按选取的候选计算，详见[推荐规则](RECOMMEND.md)。

- PUT /api/opportunities/:id/favorite 提交 `{revision}` 以收藏或确认新版本，DELETE 取消收藏。收藏不创建私人岗位或投递记录。
- GET /api/opportunities/searches 读取已保存条件和更新数。POST 提交筛选条件，每个账号最多 10 组。PATCH /api/opportunities/searches/:id 接收 `{subscribed}` 或 `{checkedAt}`，DELETE 移除。

`expectedRevision` 在两个写接口中都必须为正整数，但含义不同：

- **join**：首次加入或 `importedRevision=0` 的重新导入，传当前公共岗位 revision；failed/pending 且已有 `importedRevision>0` 时必须传上次冻结的导入版本，继续同一份快照。ready 重放接受现有导入版或当前公共版，核对并返回既有回执，不自动补建已删除的投递记录。版本不匹配返回 409，来源 closed 且无旧快照时拒绝新加入。
- **application**：必须传 ready 回执的 `importedRevision`，核对其已保存快照及私人岗位后再写入；不能用已变化的公共目录 revision 代替。私人岗位缺失、未就绪、导入版本或关联变化均返回 409。

`join.created` 表示首次建立该账号与岗位的加入回执；重试或删除私人副本后的再导入仍可能为 false。`application.created` 表示本次新建投递记录。是否完成以 `bookmark.state` 和个人入口 ID 为准，不能单看 created。客户端收到 pending 或未知写结果后应 GET 详情核对，不自动重发 POST；明确继续时后端租约与稳定的 RAG 幂等编号防止重复创建。

availability 的 active 表示来源仍列出，不代表本站逐条实时核验；采集时间超过 7 天的 active 对外变为 unknown。完整可信快照缺席可标 missing，同步失败不推定 closed。`snapshotAt`、`fetchedAt` 和来源 `lastSuccessAt` 分别是上游快照、源采集、本站成功同步时间。sourceLinkKind=board 的 URL 是来源列表入口，不能标成独立详情页。Web 不提供任意来源配置或启动同步接口；维护命令见 README。

## AI 与会话

`POST /api/ai/preview` 接收 kind、message、documentIds、可选 sessionId、sourceMode（excerpts 或 full）及 maskContacts，返回消息、材料、历史、materialChars 和 digest，不调用模型。网页创建任务时传同样的选项和 previewDigest，资料或历史改变返回 409。新会话只持久化正常问答作为后续上下文。会话详情包含 sessionTokens 和 legacySession。

- GET /api/sessions?kind=chat|interview → `{sessions:Session[]}`。
- GET /api/sessions/:id → `Session`，包含 messages、可继续读取的 activeTaskId 和 canReview。完成开场及一次回答后可以提交该场复盘。
- GET /api/sessions/history?kind=chat|interview 返回个人会话摘要。DELETE /api/sessions/:id 提交 expectedUpdatedAt，校对版本并删除该段会话。
- GET /api/ai/tasks 返回个人任务摘要，可传 kind。两个历史列表均支持 limit 与 beforeId，返回 `{items,nextCursor}`。打开历史记录只读取已保存内容。
- GET /api/ai/tasks/:id/rewrite-review 返回冻结的简历原文、版本号、文字 SHA-256 及分离后的候选正文和说明。原文无法核实时返回错误。
- POST /api/ai/tasks `{kind:'chat'|'rewrite'|'interview'|'review',message,documentIds:string[],sessionId?:string,sourceMode?,maskContacts?,previewDigest?,idempotencyKey,expectedPreferencesRevision,expectedProviderRevision}` → `Task`。
- GET /api/ai/tasks/:id → `Task`（含任务绑定的 documentIds），进行中可 800ms 轮询，输出为已收到的真实文本。
- POST /api/ai/tasks/:id/cancel → `Task`。

任务状态 queued/running/succeeded/failed/cancelled/interrupted；页面离开不伪造取消。结果含真实来源引用和 token 使用量（没有价格时不伪造金额）。任务前应显示所选资料、供应商与单次发送确认；API 本身是这次明确发送动作。新任务必须携带页面确认时的偏好修订与连接修订；变更后返回 409，页面需重新读取并确认。历史任务仍可读取，旧版任务的幂等重放仍兼容。

## 批准稿与导出

- GET /api/approved?resumeId=... → `{versions:ApprovedVersion[]}`。
- GET /api/approved/:id 读取本人已确认的版本。
- POST /api/approved `{resumeId,taskId,title,content,clientId?}` → `ApprovedVersion`。用户确认后保存。clientId 为 UUID，同一账号、内容和请求编号的重试返回原记录。
- GET /api/approved/:id/export?format=pdf|docx|md&templateId=... → 附件；templateId 可选，未指定保持原默认排版。
- POST /api/resume/preview 接收 title、content 和 templateId，返回 Base64 PDF、pageCount、shortLastPage、widowPages 和 orphanHeadings。
- POST /api/resume/export `{title,content,templateId,format}` → 附件。登录后直接导出用户当前编辑内容，不新建批准稿、不改原件、不调用模型；PDF/DOCX 应用明确版式，MD 保留内容字节。非法模板返回 422。

在模板编辑器明确点击「保存草稿」后，草稿写入当前账号的工作区。

- GET /api/template-drafts 返回本人草稿摘要。GET /api/template-drafts/:id 返回正文与版式。
- PUT /api/template-drafts/:id 接收 title、templateId、content、resumeId、approvedId 及 expectedRevision。未关联来源的两个编号分别传 null。新草稿使用新的 UUID 和修订 0，后续编辑使用服务端返回的修订。
- DELETE /api/template-drafts/:id 接收 expectedRevision，成功返回 204。删除简历或批准稿时也清理关联的排版草稿。

## 求职管理表与首页

- GET /api/dashboard → `{resumeCount,jobCount,applicationCount,interviewCount,recentSessions:SessionSummary[],applications,drafts}`。
- GET /api/applications 返回列表，省略快照正文和附件。summary=1 也省去岗位和复盘正文，打开详情时再读取。
- GET /api/applications/:id → 当前账号的单条 `Application`。
- POST /api/applications `{company,role,status,notes?,nextAt?,tracking?,submission?,clientId?}` → `Application`。新建时可传 UUID 作为 clientId，多次提交复用本人已有记录。
- PUT /api/applications/:id 同字段加 `{expectedRevision}` → `Application`。
- DELETE /api/applications/:id 需要 `{expectedRevision}`，成功返回 204。

submission 省略时保持原快照，传 null 显式清除。首次记录时传 source 和可选 pdf、jobVersionId、jobSha256、contentSha256，详见 `shared/application-tracker.ts`。需已投递时间，关联个人岗位时校验其版本。真实面试复盘、放弃原因分别写入 tracking.interviewReview、tracking.withdrawalReason。

五个看板阶段为 saved、applied、interview、offer、closed。`tracking.progress` 可细分到测评、笔试、一面、二面、HR 面、等反馈和不同结果。明确传入细阶段时，服务端据此更新看板阶段。更新只需提供发生变化的 tracking 字段，原有客户端仍可用 status 写入。

tracking 可保存城市、招聘类型、行业、届次、学历、薪资、笔试要求、公告和投递网址、开放和截止日期、滚动截止说明、JD 文本及个人目标岗位编号。开放和截止日期使用 `YYYY-MM-DD`，六个投递与面试节点及 nextAt 接受带时区的 ISO 时间。origin 是本人从岗位大全加入时的只读来源关联。完整字段见[管理表数据结构](../shared/application-tracker.ts)。修改记录和查看日历均在个人工作区完成。

管理表的 CSV 在浏览器中解析。确认导入后沿用 POST /api/applications，先按本人记录核对编号，再逐行新增。已有记录保留其人工进度。CSV 导出含表内文字、日期与链接，文件附件须从对应资料版本下载。

## 求职提醒

均要求当前账号登录和空间标记。[共享契约](../shared/notifications.ts) 定义消息、设备和设置。

- `GET /api/notifications` 返回当前有效的提醒、偏好、设备摘要和订阅公钥。最多 500 条，未读优先。
- `POST /api/notifications/read` 接收 `{ids: string[]}`，标记 1 至 500 条提醒，返回 204。不会推进岗位订阅的阅读时间。
- `PUT /api/notifications/settings` 接收完整的 NoticeSettings。提前量支持 15、30、60、120、1440 分钟，返回 204。
- `POST /api/notifications/devices` 接收浏览器 PushSubscription JSON，返回设备编号。只支持已登记的浏览器推送服务。每个账号在当前部署最多 5 台。
- `DELETE /api/notifications/devices/:id` 取消当前账号的设备推送，返回 204。
