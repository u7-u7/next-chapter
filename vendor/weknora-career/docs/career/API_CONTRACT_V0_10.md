# 私有 Knowledge Agent 研究 API v0.10

依赖165持久仓储和[行动协议](PRIVATE_AGENT_ACTION_PROTOCOL.md)。研究服务复用现有
私有原生工具、冻结模型适配、个人模型目录、预算和当前用户授权，不接普通共享
session/history/KB。研究浏览器界面与真实供应商质量验收仍需继续完成。

## 启用与权限

`career_agent: {enabled: false, allowed_model_ids: [], timeout_seconds: 30}`
是独立部署配置，默认关闭。直接问答、embedding、普通 Agent 或用户请求均不能
启用研究发送。复用个人模型凭据、隐私偏好与共享 UTC 日请求预算；capabilities
就绪不代表每次发送已获同意或预算足够。

所有路由位于 `/api/v1/career/knowledge/research`，使用当前 web_user 和实际当前
membership；普通 viewer 路由权限不授予他人的私有记录访问。机器 API key 禁止。
响应在认证/错误之前即设置 private/no-store，沿用私有正文/异常日志抑制。
正文严格拒绝额外字段、重复键、null必填字段、非整数修订/序号及 owner/lease/任意
原文/工具输出注入。未知或跨主体记录返回不可区分404。
失效或不可用的来源/已确认查询集合返回409，不暴露内部工具错误正文。

## 路由

| 方法 / 路径 | 请求 | 结果 |
|---|---|---|
| GET `/capabilities` | 无 | available/reason/models/max_steps |
| POST 空路径 | question/model_id/selections/query_ids | 201，建立会话；无模型发送或自动预览 |
| GET 空路径 | 无 | 最近20个已重新鉴权的会话摘要 |
| GET `/:research_id` | 无 | 会话、实际步骤摘要、当前head完整披露与最终原文引用 |
| POST `/:research_id/preview` | expected_revision | 201，新head预览；旧未消费预览先取消 |
| GET `/:research_id/steps/:step_id` | 无 | 本会话指定历史步骤的完整已保存消息与动作 |
| POST `/:research_id/steps/:step_id/confirm` | approved:true/expected_revision/idempotency_key | 独立占一次预算，只发送本轮；可执行该轮保存的本地只读工具 |
| POST `/:research_id/steps/:step_id/resume` | expected_revision | 只恢复已经保存的tool_pending本地读取，绝不调用模型 |
| POST `/:research_id/cancel` | expected_revision | 取消当前会话，使晚到结果不可写入 |
| DELETE `/:research_id` | expected_revision（JSON正文） | 同一事务CAS核对并删除私文，保留最小nonce/预算事实 |

创建示例：

```json
{"question":"这些材料能支持什么结论？","model_id":"allowed-chat-id","selections":[{"policy_id":"真实本人授权的UUID","generation":1}],"query_ids":[]}
```

selections必填且1–20个不重复、当前有效的本人来源；query_ids必填数组，最多20个
不重复且已明确确认成功的本人 vector/hybrid 查询，全部来源必须属于该会话。
创建/预览/读取/恢复本地工具均不自动发送embedding。问题与模型ID在会话中固定。

会话创建不承诺幂等；客户端必须阻止并发点击，遇到结果未知先读取recent核对，
不得静默重复创建。发送的idempotency_key必须是规范非零UUID；服务器仅保存摘要
并原子消费，删除后也不能复用。发送重放只返回当前状态，不构造新的发送绑定。

## 公开响应与完整披露

摘要包含id/question/model_id/status/revision/head_step_id/created_at/updated_at。
详情增加selections/query_ids/steps/head/citations；步骤摘要包含id/number/
session_revision/status/error_code/outcome/delivery_may_have_occurred/时间/output/
observed。没有模型输出或观察时相应字段为null。

head和指定步骤详情增加provider/model_name/destination/model_id、完整messages与
payload/evidence/protocol摘要；历史列表不复制每个预览的大消息正文。公开响应不
包含tenant/subject、lease、request key摘要、凭据绑定/修订、内部状态快照或model摘要。
`output`是实际严格校验的模型tool/final行动；`observed`是已保存且重建核验过的工具
命中数组。只展示真实行动/观察，不包含伪造步骤或隐藏思维。

确认绑定当前head、其不可变消息/输入/协议、当前模型与凭据/偏好。模型传输沿用
冻结的原生适配，禁用任意wire tools/缓存；研究工具只能由服务器通过私有注册表
执行。新观察只进入下一轮新披露，不能自动传给模型。

最终`output.answer`引用本轮候选编号；`citations`按模型claim/ref顺序提供从原件
重新构建的具体子引用和位置。不能把整个候选的位置冒充小段引文的位置，也不能
把模型匹配/引用的存在当成语义支持性或录用概率。

## 取消、未知与恢复

模型请求期间每250ms做一次有界持久fence，核对完整会话/head/revision/step/lease、
原文来源、成员状态、当前凭据与偏好；失效立即取消请求，落库前再次检查。
直接问答和研究回合共用相同监视实现，各自保留独立的完整绑定和准入。

模型失败、格式错误、取消/超时或准入后配置变化只产生安全静态错误码；可能已经
发送的请求保留预算，unknown不自动重试。明确取消保持cancelled；来源删除则
整个依赖会话失效。观察前后也重验fence，不能把撤销后的结果保存为成功或伪装
成空命中。合法工具故障只可保存unavailable和空数组。

已保存tool_pending可在服务重建后通过resume恢复本地只读操作；请求断开时仍可
保留该动作。恢复不发送模型、不增加发送预算，也不延长原90秒持久截止时间。
过期转unknown，不能复活。下一轮始终需要新的preview/confirm。

已有会话/history读取、取消和删除不依赖研究发送开关；停用后不能建立新预览或
发送/恢复活跃步骤。模型/凭据变化使已有预览或待恢复步骤不可执行，需取消或另建
新会话；不会自动换模型、换密钥或回退到普通共享模型。

以上为生产API行为契约；真实JWT浏览器、真实供应商、人工质量评测、OV与完整
部署/恢复/成本验收不因受控HTTP用例而被记为完成。

## 指定路径验证

`TestCareerAgentHTTPNative*` 使用实际PostgreSQL、pg_search0.25.11、pgvector0.8.4、
生产handler/service/repository与受控本地模型端点，覆盖：

- 三轮完整HTTP search→read→final；每次完整消息与实际传输一致，历史步骤可重读，
  具体子引用重建；重复confirm不再发送，CAS删除保留nonce/预算事实。
- 严格正文、独立开关、旧修订冲突、跨用户/租户与机器key拒绝；停用后历史和取消可用。
- 服务重建后仅恢复已保存的本地动作，不增加模型/embedding调用和发送预算。
- 模型动作已经保存、实际本地读取等待时中断请求；已知动作保持tool_pending，
  新服务可完成实际原文读取，不把断线当作重新发送模型的授权。
- 真实请求进行中撤销来源、取消、停用凭据、关闭个人模型传输；原生HTTP请求被取消，
  没有迟到输出；已发送预算保留。
- 供应商错误和未知工具行动只进入unknown；重放及resume均不重发模型。
- 已明确确认的vector/hybrid query经两轮研究得到原文子引用，重读工具不重新发送embedding。

这组不是从外部浏览器完成JWT登录的证明，也不是语义质量分；测试使用合成原件和
本地受控模型。独立DI无循环/默认关闭、原生单次问答与共享监视回归分别执行。

本轮本地证据：七个应用包Career专项414个顶层用例通过；原生解析用例因未设置
解释器跳过，不把本机已知的macOS内存资源守卫失败改为通过。完整原生指定回归
90个顶层用例通过、0跳过/失败；新增断线恢复用例随后以`-race`单独通过，因此
原生指定证据由两个执行段组成。四类进行中权限变化监视另以`-race`通过。
同范围vet、服务构建、14个备份脚本回归与许可证/差异检查通过。

上一增量PR#25的c92e370c在Linux CI实际通过后端/原生解析与83个原生指定用例，
包含原生解析HTTP用例；它证明165基线，不替代本增量新提交自己的CI结果。

后续已接入研究界面并完成真实JWT浏览器指定流程，详见
[研究界面与验收范围](PRIVATE_AGENT_RESEARCH_UI.md)。完整浏览器剩余路径和真实模型
质量仍单独记录，不因本API或受控端点通过而完成。
