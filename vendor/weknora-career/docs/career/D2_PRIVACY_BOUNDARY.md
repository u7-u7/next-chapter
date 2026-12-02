> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# D2 私有来源边界：安全暂存，不等于原生 RAG ACL 完成

## 当前切片决策

Career 的个人简历/JD 先进入**独立的、按 tenant + authenticated web-user subject 隔离的 PostgreSQL 暂存表及字节列**。原始文件、不可变版本与解析结果都经过同一所有权检查。暂存不是另一套 RAG，也不改变“简历/JD 最终留在原生 RAG”的完整产品目标。

这个切片**不创建**原生 `knowledge_bases`、`knowledges`、chunks、stored resources、文件路径/`resource://` 句柄、向量索引、图谱、Wiki 或可供共享 Agent/MCP 访问的缓存条目。原生知识检索、引用与模型诊断在 UI/API 中必须明确标记为尚未接入。不能把“文件已上传”或“本地解析得到文本”称为“已检索/已诊断”。

这是一条有意收紧的可交付边界，不是原生全链路个人 ACL 的完成声明。不能仅为推进界面把暂存数据复制进普通 KB。

## 为什么不把普通 KB 当私有库

在基线 `40192ace214ca046a86b590d69c1fe7286f3423e`（D1 继承）中：

- `internal/application/access/context.go` 的 `KBPermissions.Check` 允许同租户 Viewer 读取。
- `internal/application/access/knowledgebase.go` 的 `ResolveKB` 对同租户 KB 返回允许；`CreatorID` 不是个人读取 ACL。
- `internal/application/access/files.go` 的消息文件/附件有独立的同租户文件授权路径。
- `internal/application/repository/knowledgebase.go`、`knowledge.go` 有用于内部权限解析/worker 的非个人限定读取接口。
- `internal/application/access/README.md` 明确说明当前 KB grant 不替代独立文件、消息、共享 Agent 或任务边界，且有剩余 service/worker 迁移工作。

因此只改一个 ResolveKB、过滤 UI 列表、把 `is_temporary` 设为 true、给每人随机 KB ID，或在索引 metadata 记 owner 都不构成完整安全边界。本切片不对原生 KB 默认共享语义做不完整的全局改造。

## 新增可复用所有权检查

`access.RequireCareerSourceOwner(ctx, persistedTenant, persistedSubject)`：

1. 只接受已认证、正 tenant、`web_user` 主体。所有权实参必须来自持久化服务器记录，不能来自请求 body/query/path 的 owner 字段。
2. `types.CareerScopeFromContext` 以原始 caller 身份为准；拒绝原始 tenant 与后续 execution tenant 不一致、原始 user 与 principal 不一致。`WithExecutionTenant` 或 shared-agent 上下文不会变成新用户的授权。
3. 即便错误派生的上下文保留 web principal，只要带有 API-key scope 也拒绝，包含 full-access API key。
4. 只有两个持久化所有权字段都精确匹配才允许。不同用户/租户、空 owner、非法 subject 与不存在统一映射为 `ErrCareerNotFound`，不能从错误文本区分另一人的记录。
5. 角色 Admin、cross-tenant superuser、KB share/grant、task write grant、shared-agent `all`/`selected` 都不会替代个人所有权。
6. 每个 repository 查询仍必须带 tenant + subject；helper 是二次校验，不是先无范围获取任意个人数据的许可。创建时所有权由服务端 scope 设置，版本/字节与父记录绑定；后续更新不允许改 owner。

正常认证在 `internal/middleware/auth_context.go` 同时写入 principal 和 caller。无 execution switch 的旧内部测试上下文仍可使用兼容的 caller 派生。这个 helper 不授权未来异步任务；未来 worker 必须有独立的持久化 owner/source/attempt 绑定和失效检查，不能从客户端 payload 恢复任意身份。

## 暂存旁路与验证要求

| 入口 | 当前切片所需边界 | 证据类型 |
| --- | --- | --- |
| Career metadata、版本、原文与解析结果 API | 服务端 scope 限定 SQL + 持久化 owner 复核 | 实际 handler/repository/isolation tests |
| 创建/追加/删除 | 客户端 owner 属性拒绝；版本不可变；原子 scope+revision 写入 | PG 集成与错误回归 |
| 文件下载/预览 | Career 认证路由读取专用字节；不生成 native 文件句柄；private/no-store | HTTP 权限/响应头测试 |
| 普通 KB/list/by-ID/chunk/search | 不存在任何对应 native 记录或索引 | schema/source-call audit；不是 live native-search E2E |
| shared-agent/MCP/API key | 当前 Career 路由不开放这些凭据；helper 不消费相应 grant | identity/grant regression tests |
| parser | 仅输入已授权字节；不调用模型、不发布 URL、不写 native KB/index | 实际 parser测试或清楚标记未运行 |
| logs/cache | 不写原文、文件字节、凭据或可用原生引用；私有响应禁公共缓存 | 源码检查与 focused tests |

实际通过/失败/未跑的命令和测试数量以 VERIFICATION.md及集成最终检查为准；本表是检查合同，不把要求本身当测试通过。

## 必须保留的后续关口

原生个人 ACL 未完成，原生知识检索/引用尚不可用。开启原生上传或 indexing 前，必须证明个人 ACL 在同租户 shortcut **之前**贯穿以下旁路：KB/list/knowledge/chunk/by-ID/revision；download/preview/presigned/raw storage；批量导出；global search、共享 Agent、MCP、API key；worker 与重试；图谱/Wiki 派生；索引查询、缓存、删除后残留。需要同租户不同用户、跨租户、管理员、共享授权撤销、旧任务与旧链接的真实回归。不能仅依赖新的 helper 或数据库 UUID 难以猜测。

数据库运维管理员/备份的访问、磁盘加密与备份删除是基础设施治理边界，本切片不宣称抵御数据库超级用户或已经导出的副本。Docker、完整 native 启动、浏览器截图和真实模型检查的环境限制仍需逐项报告；不转成默认为通过。

`subject_id` 是带 `web_user:` 前缀的字符串，不是 `users` 表的外键。个人文档 DELETE 与 tenant 外键级联不等于账号注销/成员移除时的完整个人数据删除；后续账号生命周期必须接入 Career 数据清理并验证。成员权限被撤销后的认证拒绝与物理清除是两个不同的验收项。

## 本切片的有界源码复核

- 新的 repository/service/handler 路径只使用 Career 专用表；所有 source 查询按 tenant + subject 限定，版本下载额外绑定父 document 与 version ID。迁移以组合外键约束 document/version/blob 的一致所有权。版本更新字段不包含 owner，服务端 command 不接受客户端 owner。
- 同一用户的 quota 锁串行化容量变更；删除在事务内删除字节与版本，并清空 receipt 的目标 ID 与指纹、保留不可复活的最小重放墓碑。该描述不是 PostgreSQL 备份/WAL 物理擦除保证。
- 基线 HTTP Logger 会捕获一般 JSON 正文，这不适合 Career。D2 集成修复对整个 Career 边界不读取/缓存请求或响应正文、不记录 raw query/参数路径/原始错误；panic 值也不回显或写日志。安全 access metadata 仍可保留，用户自行填写到 request-ID 等请求头里的内容不是此规则的完整 DLP 覆盖面。当前 Langfuse 的 traced-path allowlist 不包含 Career。
- parser adapter 的审查发现并推动修补了 ZIP 盘符/控制字符路径、OPC relationship 越界/协议、扫描页计数异常及不可信 locator 字段。DOCX 位置应从不可变原件结构重新对齐；PDF 页定位来自 native reader，范围检查不等于另一个独立解析器验证了文本真实性。原始 Markdown 必须继续视为不可信文本；后续渲染不得自动加载任意图片/HTML/外部资源或执行文档指令。
- ACL 改动已执行完整 `go test -p 1 ./internal/application/access ./internal/types -count=1` 及两包 `go vet`；D1 Career repository/service/handler/router focused 回归也已通过，其中 PG 专项在这次 ACL 独立检查因未设置 DSN 明确 skip。D2 的实际 PostgreSQL/HTTP/parser/前端最终结果由集成状态记录，不能以这次静态复核替代。

本次复核未证明完整 native 登录、真实浏览器交互、第三方 reader 部署、原生索引旁路或整个应用安全性。安全暂存路径可继续本地验证，但原生个人 RAG ACL 的上述剩余关口不能删除。
