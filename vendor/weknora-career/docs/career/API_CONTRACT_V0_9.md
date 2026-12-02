# Career 私有引用问答 API v0.9

日期：2026-11-05；延续 v0.8 私有检索及 #20 引用回答传输。
164、仓储/service/handler/生产 DI/配置与真实 PG/native HTTP 指定路径已接通。
**知识页问答 UI、完整 Knowledge Agent、真实供应商及人工语义支持性质量仍未完成。**
全局知识能力的 `question_answering` 继续 false；下述独立 capabilities 表示此 API
的配置/存储/检索/模型就绪，不能将其当作完整产品或质量验收。

## 身份与部署配置

沿用 Career 当前 tenant + web_user + 活跃用户/成员/租户边界，无管理员私有读取
特权；跨主体资源404，machine key 路由403。严格 JSON、private/no-store、内容/错误
日志抑制沿用原链路。只使用专用 Career 数据与个人索引，不写普通共享 KB/消息。

```yaml
career_answer:
  enabled: false
  allowed_model_ids: []
  timeout_seconds: 30
```

独立默认关闭；embedding/面试/路线/编排开关不能启用回答。可信 allowlist 1..64，
ID和超时复用既有严格校验，1..30秒，零超时默认30。启用后，QA专用模型也进入个人
凭据页面与默认模型候选，不必同时启用其他生成模块。个人发送许可和日额度仍独立。

## 路由

前缀 `/api/v1/career/knowledge/answers`，沿用成功/native AppError envelope。

| 方法/路径 | 输入 | 返回 |
|---|---|---|
| GET `/capabilities` | — | available/reason/models；无模型 HTTP 请求 |
| POST `/` | question/model_id/mode/query_id/selections，16KiB | owner 问答意向201；不发 Chat |
| GET `/` | — | 最近20条，固定倒序；无模型调用 |
| GET `/:answer_id` | — | 完整披露、执行状态、结果和重建子引用 |
| POST `/:answer_id/confirm` | approved:true/idempotency_key:UUID，8KiB | 一次执行或原状态/结果200 |
| POST `/:answer_id/cancel` | `{}` | 取消200；终态冲突409 |
| DELETE `/:answer_id` | 无 body 或 `{}` | deleted:true；内容删除，最小墓碑/额度保留 |

所有创建字段必需且不为null。仅接受以下两种服务器检索入口：

```json
{"question":"quasar","model_id":"allowed-chat-id","mode":"keyword","query_id":"","selections":[{"policy_id":"UUID","generation":1}]}
```

keyword 使用已有私有原生关键词 service，最多10候选。vector/hybrid 要求
`selections:[]`，`query_id` 为当前本人已确认成功的同模式持久 query；问题必须逐字
等于该 query 的文本。免费读取现有向量/混合结果，不暗中重发 embedding，结果超过
10候选时拒绝，要求明确新建较小的 query，不静默裁剪。客户端不能提供 hits、owner、
原文、位置、哈希、模型摘要、租约或自称已经同意的 snapshot。

## 意向、执行与引用

View 包含 id/question/mode/query_id/model_id/provider/model_name/destination、完整
`messages:[{role,content}]`、服务器固定 evidence、status/error_code、
delivery_may_have_occurred、created_at/expires_at、output和citations。
未完成/未知/取消的 `output` 为 JSON null，不是空成功回答。

消息逐字持久保存，包括原生固定 schema 后缀。独立绑定 payload/evidence/protocol/
model摘要与个人凭据修订；同意仅覆盖这一份文本和接收方。意向5分钟有效。
空命中保存 `no_evidence` 本地拒答历史、claims为空；没有 Chat、额度或有效发送租约。
零命中记录不含来源片段依赖，仍按当前本人读取并随身份失效删除。

非空：`awaiting_consent → sending → succeeded | unknown | cancelled`；awaiting也可
cancelled。确认事务内按当前主体锁核对全部来源、完整快照/协议、密钥修订、个人
发送许可和UTC日额度，持久一次 answer reservation、请求key墓碑与服务器 lease。
随后事务外原生非流式 Chat，最多30秒；持久 deadline 为消费时间后90秒。
重复确认或刷新只重读，不发第二次。可能已发送的失败/取消/非法输出/密钥变化保持
额度事实；未知结果不可自动重试，只能由新意向再次披露/确认。

模型调用前后各执行持久 fence，在途250ms轮询授权，来源/身份/凭据/任何偏好修订
变化会阻断晚到答案。服务崩溃遗留 sending 在 GET/最近读取时按实际DB截止时间转
unknown，不重新发送。当前没有独立后台 answer reconciler，不能称所有无人读取
的过期状态已主动清理；164+离线恢复的安静检查仍拒绝 sending/有效未确认意向。

模型返回后仓储独立重验JSON/逐字引用，并从完整原件为每个子范围重新计算哈希和
原生位置。citations 顺序与 claims中引用顺序一致；不继承整段 locators 冒充子引用。
任何结果重读都重新检查成员和不可变来源，不依赖供应商在线，不再消费额度。

引用存在只证明该位置的原文确实存在，不证明回答语义正确或原文事实真实；回答仍
是模型建议。人工支持性标注、无证据/误导资料质量、真实模型回归单独验收。

## 删除、约束与容量

任一实际引用候选依赖的 policy/generation、原件或 extraction 删除/撤销，整个问题/
证据/消息/答案级联删除，不悄悄缩小来源。成员/用户失效变化和租户失效同样清除，
迟到Complete不能重建。每次读取重新定位和鉴权，不把历史命中当读取许可。
人工删除也立即阻断在途结果；不承诺收回已发给提供方、下载、备份/WAL的副本。

最小请求key墓碑不含问题/证据/输出，原记录消失后引用置null，防止旧key借新意向
再次消费。UTC请求额度不因删除/未知退还；请求数不是token或人民币账单。
最多1000条/owner、16MiB快照/消息/输出/问题总容量、10000个key墓碑、2个活跃发送；
容量超限拒绝，不截断证据。独立保留期限、历史分页和后台清理仍需后续完整设置验收。

164不安装任何扩展。UPDATE状态、不可变来源、预算发送标记、最小墓碑与来源依赖均
受数据库约束/触发器保护，直接插入已消费状态不能绕过预算。DOWN仅允许空内容/墓碑
且无answer额度事实，不能为回滚丢弃真实发送记录。whole-file golang-migrate实际
验证非空拒绝、依赖VIEW导致中途失败时回滚先前trigger删除，以及空DOWN/UP。

## 本地验证与未测范围

受控合成数据，Go1.26.0、真实 PostgreSQL17 / pg_search0.25.11 / pgvector0.8.4。
原生六包70顶层/101含子场景，69必需用例逐一匹配，零失败/跳过；覆盖原有检索/
偏好/密钥/生命周期及新问答，不只跑新增包。原生HTTP包含真正TCP模型服务及生产
handler/service/repository，关键词、vector、hybrid、披露零请求/一次Chat、免费重读、
跨主体、拒答、来源在途撤销、密钥准入前/后停用；身份为合成typed context，非JWT。

普通7包Career应用403顶层/722含子场景通过，零失败，另1原生Python/HTTP因该命令
未设置解释器跳过。原问答适配/面试/路线/编排7包 `-race` 64顶层/231含子场景通过；
真实PG问答7顶层/19含子场景 `-race` 通过。新迁移whole-file driver后续加强项单独
复验通过。14工具测试、9包native-tag vet、许可证bundle、格式/diff检查通过。
5个原生HTTP顶层/9含子场景 `-race` 通过；完整 `cmd/server` 构建通过，保留既有
macOS duplicate-lc++ linker warning。配置/CI YAML使用既有docreader虚拟环境解析通过，
没有为此新增依赖。

最初凭据夹具列名与 HTTP RawMessage 的null断言错误已修正；最终通过记录不抹去
首次失败。没有真实提供方/付费调用、原用户资料传输、生产运行库迁移或实际新容器
验收；原16173/profile草稿未操作。问答UI/真实登录/Agent、真实质量、安全换新供应商、
OpenViking同条件评测与原完整PRD其余要求继续保留。

后续问答页面、真实登录/重启/取消/引用与作用域清理指定证据见
[浏览器记录](ANSWER_BROWSER_ACCEPTANCE_2026_11_05.md)；不覆盖完整Agent或真实质量门禁。

后续全局直接问答readiness已消除依赖环并接通，含实际密钥停用前后核验；
详见 [私有Agent工具与状态](PRIVATE_AGENT_TOOL_BRIDGE.md)。历史全局false说明仅对应本版本
初始快照，不能据此声称后续实际QA仍恒false；完整研究Agent仍单独未完成。
