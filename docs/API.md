# 下一程 API 与开发分工

独立 Web 与 Node.js BFF；WeKnora 仅通过服务端适配器提供认证、私有资料存储和 RAG，Pi SDK 是唯一 AI 调用层。浏览器不接触底层服务凭据或模型 Key 的旧值。

所有响应直接返回 JSON 数据（不包 success/data）；错误为 `{error:{code,message}}`，所有 /api 请求使用同源 HttpOnly 会话 Cookie。客户端 fetch 使用 credentials: include。运行端口：Web 16200，BFF 18100。

## 认证

- GET /api/auth/me → `{user: User|null}`。
- POST /api/auth/login `{email,password}` → `{user}`。
- POST /api/auth/register `{name,email,password}` → `{user}`，注册后登录。
- POST /api/auth/logout → 204。

## 用户配置

- GET /api/settings → `Settings`。
- PUT /api/settings/providers/:id `{expectedRevision,apiKey}` → `Provider`；id 为 deepseek/openai/anthropic。保存仅存储、不调用模型。
- DELETE /api/settings/providers/:id JSON `{expectedRevision}` → `Provider`；清除密文并停用，保留修订。
- POST /api/settings/providers/:id/test → `{ok,modelId,message}`；明确触发的少量真实模型请求，无资料正文。
- PUT /api/settings/preferences `{expectedRevision,providerId,modelId,allowAi,dailyLimit}` → `Preferences`。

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
- POST /api/ai/tasks `{kind:'chat'|'rewrite'|'interview'|'review',message,documentIds:string[],sessionId?:string,idempotencyKey}` → `Task`。
- GET /api/ai/tasks/:id → `Task`，进行中可 800ms 轮询，输出为已收到的真实文本。
- POST /api/ai/tasks/:id/cancel → `Task`。

任务状态 queued/running/succeeded/failed/cancelled/interrupted；页面离开不伪造取消。结果含真实来源引用和 token 使用量（没有价格时不伪造金额）。任务前应显示所选资料、供应商与单次发送确认；API 本身是这次明确发送动作。

## 批准稿与导出

- GET /api/approved?resumeId=... → `{versions:ApprovedVersion[]}`。
- POST /api/approved `{resumeId,taskId,title,content}` → `ApprovedVersion`，由用户明确确认，可编辑后保存。
- GET /api/approved/:id/export?format=pdf|docx|md → 附件。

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
