# 独立召回候选进入面试上下文

状态：迁移168、仓储/worker、原生最终消息和面试页已接通。合成资料在真实OpenViking查询、真实私有解析/Redis、受控本机模型和实际登录浏览器中验证；不是模型质量验收，也不表示其他模块已接入召回。

复用[167查询许可](MEMORY_RECALL_HTTP.md)和[面试记忆最终披露](MEMORY_CONTEXT_CONTRACT_V1.md)，不用远端摘要/正文作为权威，不新建数据库。

## 三份不同许可

1. 记忆确认与独立投影：允许某一确认修订按用途/期限写入指定OpenViking部署。
2. 独立查询：准确query+固定投影范围逐次预览/同意，查询记录有效5分钟。
3. 面试模型发送：显式选择返回候选，重新生成完整最终system/user消息，另行同意后才可发给所选模型。查询成功或候选出现不会自动选择/发送。

查询五分钟只限制新的候选选择/模型预览。模型预览建立时必须证明query当前成功且实际返回了该projection/memory/revision，服务端重建canonical正文。冻结后的模型预览固定独立的发送范围；网络许可仍要用户明确确认才产生，不再依赖会被TTL/本人删除清掉的query行；**仍要求其投影grant的用途、接收方、期限、ready、来源和活动身份在确认/发送/在途/发布时有效**。

删除query不撤回已独立形成的模型许可；撤销/过期projection或来源变化则阻断后续发送，包括带有该历史依赖的问答。不把失效的召回引用悄悄降级成手选记忆。本人仍可只读已生成历史；删除原memory仍走已有级联预览并删除依赖会话、披露和来源关系。

## HTTP与最终消息

原面试generation-intents端点不变。selected_memories支持可选、严格的recall对象：

```json
{"memory_id":"…","expected_revision":2,"recall":{"query_id":"…","projection_id":"…"}}
```

两ID为规范非空UUID，不能提供正文、owner、用途、期限、目的地址、fingerprint等权限字段；present-null、缺字段、额外字段、重复键拒绝。手动选择不提供recall，原字段/JSON顺序/协议保持不变。

最终server-built SelectedMemory可包含recall:{query_id,projection_id,purpose:interview_practice,use_until}；HistoricalMemory可包含recall_grants数组。完整内容在最终消息预览中展示。query文字不送入模型，远端score不作为能力/引用证据；memory/query/projection标识均不能当source_references或answer_references。

顶层context/v1保留向后兼容的可选扩展。没有召回元数据时，旧nil/manual路径的JSON、最终消息及协议指纹逐字不变；有召回元数据时采用不同wire版本和固定instruction/指纹，防止旧worker默默丢掉新字段后发送。四类原生API请求组装均按完整冻结消息核对。

面试intent有效期和run deadline取原上限与所有相关grant use_until的较早者，SQL最终转换/发布守卫使用DB时钟。worker沿用现有250ms复核与取消机制；可能已经发送后撤销不退款/不声称远端忘记，迟到结果不得发布。

## 不可变来源关系与部署

168增加career_interview_intent_projection_links、run_projection_links、session_projection_links。每条绑定本人的原memory link、精确projection/query审计ID、修订、purpose和use_until；query无FK，避免查询清理破坏独立模型许可。原memory link删除时级联清理。多个历史query/grant不能合并丢失；加载/复制/发布都精确比较冻结来源集合。

运行仓储由可信operator配置注入当前recipient digest。未配置/禁用时拒绝新的召回模型使用，既有手选记忆仍沿原权限运行。接收方、身份、当前修订、来源、用途/期限及全部历史grant每次重核；浏览器标识不是授权。

**168必须停止同库旧API和worker后迁移，不能滚动混跑。** 旧wire校验只能防旧worker处理新intent，不能阻止旧API忽略新历史关系而创建另一个旧格式intent。实际联调已核对零活动任务、关闭三组同库旧进程/端口，再运行标准迁移。空down/up支持；有桥接来源事实时拒绝down，不静默丢失许可记录。

实际结果见[桥接验收](INTERVIEW_RECALL_ACCEPTANCE_2026_11_06.md)。后续169[原生用途/期限](MEMORY_USAGE_POLICY.md)进一步约束所有手选、历史与投影：旧无策略记录仅私有保存，新的原生策略期限和投影期限都必须有效。其他消费端、真实模型与人工质量、完整派生摘要/缓存清理及部署恢复仍未完成。
