# 个人模型偏好、发送隐私与请求预算

当前设置页另显示当日回答用量。它按预留的 UTC 日期统计回答次数、有效计数、
已报告用量的失败回答以及按币种分组的估算。缺失和零金额分别展示，源删除后
仍可核对原数字账本。结果沿用配置费率，实际应付金额以供应商账单为准。

日期：2026-11-05。范围：持久化默认对话模型、模型发送许可、面试记忆许可和 UTC 日请求
上限，并接入编排、面试、路线的真实发送边界。后续个人对话密钥见
[161 独立契约](PRIVATE_MODEL_CREDENTIALS.md)；自动保留清理、token/货币成本、embedding
凭据和真实供应商验证仍未完成，不能把这些增量标为完整设置/成本模块已验收。

## API 与数据

`GET /api/v1/career/preferences` 返回 preferences、usage、models、models_available。
`PUT` 接受完整字段 expected_revision、preferred_chat_model_id、allow_model_transmission、
allow_interview_memory、daily_model_call_limit。上限整数 0..10000，0 阻止新发送。
所有路由为当前活动 web user + tenant + 精确成员；API-key 默认拒绝、管理员无跨用户
读取能力。客户端 owner、api_key、时间、usage/ledger 字段全部拒绝。JSON 限 16 KiB，
拒绝重复/未知/null 必填、不合法 Unicode；private/no-store 和 payload 日志抑制保持。

无保存行时 revision=0，发送许可 false、记忆许可 false、上限 0；不是自动同意。
首次 PUT expected_revision=0，后续准确 CAS +1。冲突 409，不覆盖另一页面。
页面核对时会以基线、草稿和最新值逐项合并，仅保留明确修改过的设置。两边对同一值
有不同修改时需逐项选择，载入后再保存。见[并发偏好验收](PREFERENCES_CONCURRENT_PRIVACY_ACCEPTANCE_2026_11_19.md)。
创建/更新时刻使用数据库时钟，并保留已保存的较晚时刻；应用主机落后 PostgreSQL
或时钟校正不能让有效 CAS 保存被单调时间 guard 拒绝。真实原生库复现了约 9–35 ms
的跨主机差异，补充固定“已存时刻超前”回归，不修改机器时钟或放宽 guard。
默认模型只能新设为可信部署实际允许的目录项；当前不可用的已保存选择可以保留或
清空。目录失效不会阻止关闭发送。这里只读取 native capability 元数据，不测试模型。

编排、改写、简历诊断、面试、学习路线、引用问答和配对回答都可核对个人权限、预算，
并明确使用当前流程允许的默认模型。引用问答和配对回答在新草稿中提供此操作，已绑定
到披露的模型和待核对请求继续使用原选择。研究 Agent 在新表单预选仍可用的默认模型。
选择只改变本地草稿，预览与发送仍分别操作。见[问答默认选择验收](ANSWER_MODEL_DEFAULTS_ACCEPTANCE_2026_11_19.md)。

## 实际发送边界

160 创建 owner-scoped preferences 和不包含正文/凭据的 request reservations。
编排/面试在 ConsumeSend、路线在一次确认发送前，在现有 owner 锁和来源/成员复核
事务内检查个人许可及当日剩余额度，然后记录一条 reservation 与发送 marker 原子提交。
ledger PK 绑定 owner + operation + run UUID；三条流程共用 UTC 日上限。数据库 trigger
锁定个人策略，阻止超额插入、无当前 reservation 的新 marker 与修改/删除已有预算事实。

UTC 日期来自数据库时钟，不信任客户端日期。计数表示已预留/可能发送，不代表成功、
实际计费或已消耗 token。提供方失败、取消、超时、结果未知均不自动退回；源件/运行
删除不级联删除预算事实，避免删除记录重置额度。租户删除时按所属个人策略级联。
偏好行不提供删除重建入口；重置通过更高修订 PUT，不清除 ledger。

没有已保存策略或关闭发送时，真实发送被拒绝；带选中/历史记忆的面试另需记忆许可。
每次用户内容披露和发送同意仍分别需要，保存设置不等于同意任何具体资料发送。
已消费的在途运行会继续检查当前许可；撤销使本地请求有界取消/停止持久化结果，并
保留可能送达/unknown，不承诺撤回提供方已收到的数据。降低预算仅阻止新请求，不
撤回已预留请求。默认模型变化不偷换已有明确选择与冻结披露。

## 迁移与验证

160 的 installer 为已存在的三个 native generation 表安装 budget marker guard，保持
历史 fixture 分层测试；生产启动时三表均已由前置迁移建立。DOWN 遇到任何个人偏好
或预算事实拒绝；未知依赖导致失败时原子恢复 guard。没有 plaintext 密钥字段或新
provider transport。未来凭据输入必须严格加密，不能沿用缺 key 时的明文兼容路径。

计数从本功能安装后的新 reservation 开始，不回填无法核验的历史供应商调用。升级前
已经消费发送标记而没有 reservation 的在途运行不再继续，保留可能已送达的未知状态。

本地真实 PG 验证：默认关闭、CAS、同/跨租户、撤权、并发竞争最后一份额度、跨流程
共用上限、同运行无二次扣减、无 reservation 的 marker 被拒绝、删除来源保留计数、
关闭权限后在途变 unknown、面试记忆许可拒绝时不预留次数、160 UP/DOWN 与失败回滚。
旧受控发送 fixture 显式为合成 owner opt-in，不在生产创建默认许可。

真实登录浏览器：合成账号将上限 0→2 保存 r1，刷新仍为 2；第二页保存 4 得 r2，
第一页草稿 3 保存遇 409，读取最新 r2=4 后草稿仍为 3，用户明确按新修订保存为 r3。
发送/记忆开关始终 false，真实 provider 调用数 0，已预留数 0；运行库现 160/dirty=false。
[保存证据](evidence/2026-11-05/preferences-saved-revision-3.jpg) /
[冲突证据](evidence/2026-11-05/preferences-conflict-retains-draft.jpg)。

页面单测覆盖只读挂载、完整请求、冲突与显式 rebase、未知保存匹配核对、草稿阻止离开、
拒绝清除、默认模型仅在当前允许列表可用。完整旧模型/资料回归、native HTTP、typed
context 与浏览器/JWT 分开记录；模型选择动作在无真实模型部署时由受控目录单测验证。
未把这些测试当成真实模型质量、费用、保留清理或全部十项任务已完成。

实际命令与结果（本地未提交工作树；远端以新 PR 的准确 head 另核）：

- Go 1.26.0，`go test -p 1 -tags career_native_index -count=1 -json`，六个影响包，
  `-run '^TestCareer(Preferences|NativeIndex|NativeKnowledge|Knowledge|IntegrationPostgresReconnect|NativePrivate|OwnerIndexNative|JobFiles)'`：
  57 顶层、76 含子场景，零失败/跳过；38 个 workflow 必需用例全部在成功事件内。
  测试使用独立数据库，未在浏览器验收库执行固定 namespace 的原生测试。
- 八个影响包的 `go vet -p 1 -tags career_native_index` 退出 0。
- `go test -race -p 1 -count=1 ./internal/application/repository -run
  '^TestCareerPreferencesPostgresConcurrentBudgetAndOtherWorkflow$'`：独立真实 PG 上通过，
  并发争抢最后一次额度只有一个成功，随后路线确认因共用额度耗尽被拒绝。
- Node 24.22.2，`npm test -- src/views/career/*.test.ts src/components/career/*.test.ts`：
  419 通过，零失败/跳过；`node --test src/assets/theme/styleGuard.test.mjs`：10 通过。
  `npm run type-check` 与 `npm run build` 通过；生产构建仍提示既有大 chunk 警告。
- 当前运行库元数据复核：160、dirty=false、三个发送 marker guard；合成账号保存修订
  3、日上限 3、发送与记忆 false，reservation 共 0。API 运行日志未包含配置中的秘密
  值或设置请求字段。迁移前已有独立本地备份；尚未将其当作备份恢复验收。
