# 私有研究Agent行动协议与冻结模型回合

日期2026-11-05；依赖#23。实现完整研究设计的行动/观察领域与单次模型传输，
**尚未注册研究API、持久会话/步骤预算控制器或研究UI**。既有直接引用问答不受此
协议代替，不能将下面三轮测试称为完整生产Agent或真实模型质量通过。

## 输入与本地动作

`careeragent.State` 保存服务器固定来源policy/generation/basis/原文长度、固定已确认
query IDs和实际工具观察。ModelInput只投影来源序号/种类/长度、query数量、工具
定义、问题、实际历史动作/结果引用和候选文本；不把owner、文档UUID/哈希或query
UUID发送给模型。完整来源与query身份另绑EvidenceDigest，等长query列表不能互换同意。

模型返回一个tagged JSON：

```json
{"action":"tool","tool":"career_read_private_range","arguments":{"source":1,"start":3,"end":9}}
```

或：

```json
{"action":"final","answer":{"status":"insufficient_evidence","claims":[]}}
```

工具名称、参数schema、严格参数校验与#23实际私有工具共用同一版本化定义，消除
复制的参数规则；原生wire tools依旧禁用。每次只提出一个本地读动作，没有reason/
thought字段，模型不能声称自己已经执行操作。读范围还受固定来源真实长度约束，
query序号不得超过已绑定数量，owner/KB/路径/URL/任意tool均不接受。

服务器取得真实工具结果后才Advance：观察含原动作、success或安全unavailable及
精确来源命中，失败必须空命中；成功read必须恰一个与所请source/rune完全一致的
引用。关键词命中数量受该动作limit约束；每条引用重新核对完整basis/quote/hash。
该领域方法不执行工具、不验证实时ACL或消费预算，调用者必须使用已验证的私有工具。

最多8模型轮/7本地工具、70个去重候选、256KiB模型输入/1MiB内部状态/32KiB模型输出。
同片段跨轮稳定使用同一候选ID；新片段只进入下一轮新的完整披露。第8轮只允许final。
不截断历史/片段，不用空成功掩盖容量或解析错误。工具暂不可用可以在剩余预算内
明确提出重试，但模型HTTP回合不会自动重发。

最终回答最多引用10个候选：严格保留原文和输出结构，按被引用的候选重映射到
已有careeranswer验证器，逐条检查rune/quote/ID与引用数量；不能将未知/null/缺失字段
删除后伪装成合法输出。记录保留原始行动字节以供仓储独立重验，不记录隐藏思维。
引用存在仅是文本定位，不证明语义支持或资料真实。

## 单次冻结传输

`careeragentmodel` 默认关闭/显式allowlist，使用既有个人模型目录与冻结原生四协议，
完整system/user+固定schema后缀先BuildDisclosure。Input里工具定义是已披露的文字
数据，ChatOptions.Tools/Format均为空；不执行模型返回的wire tool call。

内部permit绑定当前web_user/tenant、session UUID/revision、服务器step/intent/run/
lease UUID、实际step号、payload/evidence/protocol/model四摘要及截止时间。
必需fence在实际Chat前后核对完整持久身份；复制/并发permit共享atomic最多一次。
30秒/绑定deadline、缓存关闭、无自动重试/隐藏协议切换/多模态/错误原文外泄；
返回前重新检查当前模型/个人凭据修订，非法输出、撤权、取消或配置变化没有成功行动。

**TrustedPermit本身不验证同意/预算。** 未来生产步骤仓储必须先按当前source/member/
credential/preferences/nonce原子准入并记独立agent预算，才可构造permit。未完成
这个控制器前，本模块不提供公共发送入口，不用受控测试的fence冒充真实持久准入。

## 指定直接证据与剩余关口

- 新领域和适配器与旧引用回答4包常规/竞态各26顶层/137含子场景通过，零失败/跳过。
  包括固定工具/参数、真实读动作结果对应、字段/Unicode/hash/范围、候选>10后的
  最终子集、等价状态恢复/私有身份分离、步数上限、并发复制permit、前后fence、
  超时/取消/上游错误/凭据变化及拒绝自动续轮。
- 四种实际原生request builder的受控内存HTTP逐消息等值、无wire tools、private
  marker/无正文日志通过。这是协议测试，没有供应商socket/付费调用。
- 单独原生PG/TCP整合：受控模型提出search→真实私有关键词工具→下一轮提出read→
  真实原文subrange工具→第三轮final引用，逐轮新permit、工具和Advance不增模型
  请求，恰3次HTTP；snapshot JSON往返仍可重建，源撤销阻断后续读。
  permit/fence由测试显式构造，**不是生产持久预算、JWT、API或浏览器证据**。
- 共享provenance校验提取到careeranswer.ValidBasis，复用原有边界，不构造虚假
  quote来验证metadata；模型最终答案继续用原有独立验证。

生产持久source依赖、会话head/revision CAS、每步消息/nonce/预算、已保存模型动作与
本地观察分开落库、未知/取消/重启、研究API/UI仍待接通；后续按已批准Agent设计继续。
真实换新供应商、人工支持性、实际OV/同条件评测及原十模块/十五路由最终要求均保留。

最终六包实际PG/native75顶层/106含子场景，74必需用例逐一匹配，零失败/跳过；
七包普通应用406顶层/725含子场景通过，另1原生Python/HTTP因独立命令未设置解释器
跳过。六包vet、完整server构建、许可证/格式/diff/bash/YAML通过，保留既有macOS
duplicate-lc++ warning。没有前端改动或新浏览器/真实供应商/DB持久步骤声明。
