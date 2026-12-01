# 下一程 API 与开发分工

独立 Web 与 Node.js BFF；WeKnora 仅通过服务端适配器提供认证、私有资料存储和 RAG，Pi SDK 是唯一 AI 调用层。浏览器不接触底层服务凭据或模型 Key 的旧值。

所有响应直接返回 JSON 数据（不包 success/data）；错误为 `{error:{code,message}}`，所有 /api 请求使用同源 HttpOnly 会话 Cookie。客户端 fetch 使用 credentials: include。运行端口：Web 16200，BFF 18100。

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

- GET /api/documents?kind=resume|job → `{documents:RagDocument[]}`。
- POST /api/documents multipart 字段 file/title；PDF/DOCX 简历存储→解析→个人索引，返回 `RagDocument`。
- POST /api/jobs `{title,text,company?}` → `RagDocument`。
- GET /api/documents/:id?kind=resume|job → `RagDocument`。
- GET /api/documents/:id/text?kind=resume|job → `{document,text,versionId}`。
- DELETE /api/documents/:id?kind=resume|job → 204。
- POST /api/rag/search `{query,documentIds?:string[]}` → `{query,hits:RagHit[]}`。

每次资料操作由当前用户的底层认证执行，不借 owner token。上传表单应说明资料会建立仅个人可用的检索索引。

## AI 与会话

- GET /api/sessions?kind=chat|interview → `{sessions:Session[]}`。
- GET /api/sessions/:id → `Session`（含 messages）。
- POST /api/ai/tasks `{kind:'chat'|'rewrite'|'interview'|'review',message,documentIds:string[],sessionId?:string,idempotencyKey,expectedPreferencesRevision,expectedProviderRevision}` → `Task`。
- GET /api/ai/tasks/:id → `Task`（含任务绑定的 documentIds），进行中可 800ms 轮询，输出为已收到的真实文本。
- POST /api/ai/tasks/:id/cancel → `Task`。

任务状态 queued/running/succeeded/failed/cancelled/interrupted；页面离开不伪造取消。结果含真实来源引用和 token 使用量（没有价格时不伪造金额）。任务前应显示所选资料、供应商与单次发送确认；API 本身是这次明确发送动作。新任务必须携带页面确认时的偏好修订与连接修订；变更后返回 409，页面需重新读取并确认。历史任务仍可读取，旧版任务的幂等重放仍兼容。

## 批准稿与导出

- GET /api/approved?resumeId=... → `{versions:ApprovedVersion[]}`。
- POST /api/approved `{resumeId,taskId,title,content}` → `ApprovedVersion`，由用户明确确认，可编辑后保存。
- GET /api/approved/:id/export?format=pdf|docx|md&templateId=... → 附件；templateId 可选，未指定保持原默认排版。
- POST /api/resume/export `{title,content,templateId,format}` → 附件。登录后直接导出用户当前编辑内容，不新建批准稿、不改原件、不调用模型；PDF/DOCX 应用明确版式，MD 保留内容字节。非法模板返回 422。

AI 建议不自动覆盖原件，不编造资历、指标或录用概率。

## 投递与首页

- GET /api/dashboard → `{resumeCount,jobCount,applicationCount,interviewCount,recentSessions:Session[]}`。
- GET /api/applications → `{applications:Application[]}`。
- POST /api/applications `{company,role,status,notes?,nextAt?}` → `Application`。
- PUT /api/applications/:id 同字段加 `{expectedRevision}` → `Application`。
- DELETE /api/applications/:id → 204。

status 为 saved/applied/interview/offer/closed。手动记录，不向招聘方发送。

## 分工

主 agent：根依赖、shared/contracts.ts、server 除 rag 外全部、集成与测试。
UI agent：web 除 ApiKeysPage.vue/AuthPage.vue 外全部（含 package-independent Vite/TS 配置）。
Key agent：仅 web/src/pages/ApiKeysPage.vue 和 AuthPage.vue。
RAG agent：server/src/rag/**、scripts/start-rag.py、docs/RAG_SETUP.md，以及首次写入私有 .env 的 RAG/PG 配置；写好通知主 agent 再合并开发 Key，避免同时修改。
