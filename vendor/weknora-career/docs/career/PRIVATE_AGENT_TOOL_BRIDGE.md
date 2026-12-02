# 私有 Agent 工具与直接问答能力状态

日期2026-11-05，依赖#22。落实完整Knowledge Agent设计的工具/状态边界；
**不是多轮研究Agent已上线的声明**。会话/步骤持久化、模型行动协议、每轮完整披露/
确认和研究UI仍按 `../plans/2026-11-05-private-knowledge-agent-design.md` 继续实施。

## 现有原生能力的复用

复用原生 `types.Tool`/`ToolRegistry` 和实际 Career 个人来源、ParadeDB 关键词、
pgvector/混合query及原文定位。普通Agent的session/共享KB语义、参数日志、类型转换
和结果截断不适用于逐字私有披露，新增显式 `ExecutePrivateTool` 路径：

- 仅服务器构造的封闭只读工具类型；普通 `ExecuteTool`、内部普通execute和直接
  `Tool.Execute` 均不能进入该私有执行。独立上下文标记不授予访问或传输权限。
- 必须有执行前后fence；严格JSON、无类型修复、无MCP/普通执行fallback。
  输出限128KiB，超限直接失败，不截短原文或改变quote范围。
- 只接受text-only成功输出，不接受Data/图片/文件/suspend等旁路载荷；返回自有值。
  错误、panic、过期/取消和撤权统一安全静态错误，没有参数、正文或panic堆栈日志。
- 工具原始callback仍是受信服务器代码；标为私有不能使任意写操作或不安全callback
  自动变安全。本增量只提供实际本地只读适配器，不暴露公开工具调用HTTP路由。

`CareerAgentTools.Bind` 绑定当前web_user/tenant、1..20份明确来源的固定basis与可选
1..20个已确认query。输入列表、basis指针和schema均复制。模型参数不能选择owner、
tenant、任意policy/KB、路径或URL。每个调用10秒合作式context边界，执行前后从当前
主体重新校验所有来源代次/版本/授权；底层原件与索引仓储也重新验证成员与原文。

## 三种本地工具

| 工具 | 模型参数 | 结果 |
|---|---|---|
| career_search_private_sources | query、limit(1..10) | 仅固定来源的实际关键词命中、固定来源序号与原文引用 |
| career_read_private_range | source(固定1-based序号)、start、end | 最多512个原文rune的精确quote/hash/原生位置 |
| career_read_confirmed_query | query(固定1-based序号) | 已独立确认的vector/hybrid结果，不创建或重发embedding |

query的全部选中来源与版本都须在本会话固定范围，不能只检查实际hits而忽略零命中
的范围外来源。检索引用重新校验source/basis/rune/hash/有限分数；工具结果是待下一轮
披露的不可信数据，不证明语义支持，不自动授权把原文发送给提供方。

当前只读工具工厂已在生产DI注册，专用toolset没有普通Agent registry导出；本增量
没有把它加入普通共享session/MCP或开放一个可以提交owner的公共调用入口。完整
Agent协调器随后消费该接口，不能把单次工具测试称为完整自动研究流程。

## 全局直接问答状态

提取仅依赖个人存储、不可变部署allowlist与私有模型目录的 `CareerAnswerReadiness`。
它不依赖KnowledgeService或完整AnswerService，因此Knowledge→readiness与
Answer→Knowledge的生产图没有循环。

全局 `question_answering` 在真实检索与回答存储/允许对话模型同时就绪时为true，
独立API仍额外核对可用检索。开关关闭、存储或模型不可用时为false；身份拒绝保持
拒绝。关键词/vector可独立工作。该字段表示现有直接引用问答路径可用，不表示
完整Agent、语义质量、当前用户已同意本次发送或还有付费额度。

在自有18090测试服务重新构建/启动后，实际原生登录：global QA=true且answer API
available=true；停用本人的合成对话密钥后两者false，keyword仍true。提供方计数保持
chat4/embedding2、无新调用，个人发送许可仍false，最终合成对话凭据blocked。
旧原profile草稿、其他运行库与已撤销的来源未操作。

## 实际验证

- 原生工具整个包：781顶层/1428含子场景，所有层级零失败/跳过，包含普通工具回归。
  普通负向测试仍按既有规则产生合成错误日志，不冒充全包日志为空。
- 新私有路径的独立capture证明参数/正文/上游错误/panic不进入标准或应用日志；
  前后guard、直接/普通路由拒绝、无coerce/截断、schema复制、载荷/容量/取消均覆盖。
- 六包实际PG/native：74顶层/105含子场景，73必需用例逐一匹配，零失败/跳过。
  包含实际来源搜索/原文subrange/hash、同租户另一用户/execution pivot/machine key、
  source撤销，以及既有vector/hybrid真实query的工具免费重读。
- 七包普通Career应用406顶层/725含子场景通过；零失败，另1原生Python/HTTP因该
  独立命令未设置解释器跳过。新私有工具与service竞态2包6顶层/19含子场景通过；额外生产DI竞态构造
  检查单独核验，不以未完成进程预先算通过。
- native-tag相关5包vet、完整server构建、许可证/格式/diff/bash检查通过；保留
  macOS既有duplicate-lc++ linker warning。CI增加整个原生工具包与73个必需native用例。
- 没有前端改动或本head新浏览器/全路由测试；#22对应前端CI单独核验并记录。

原生传输依然拒绝任意wire tools/图片；本增量没有放宽它。模型行动协议、独立逐轮
发送同意/预算、私有持久会话/步骤/观察和完整研究界面仍未完成。安全换新供应商、
人工标注支持性、OpenViking实际投影/对照及全部十模块/十五路由最终验收继续保留。
