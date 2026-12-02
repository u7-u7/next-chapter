> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# 已确认内容编排稿 DOCX 纯渲染基础

## 边界

`careerdocx.Render(Document) ([]byte,error)` 只消费服务端已授权、已重建、按批准 block_order 排序的纯文本 AST：`Document{Blocks: []Block{Paragraphs: []string}}`。一段对应一个完整 claim value；不得加入 JD、证据摘录、模型理由或内部 ID。它不接受文件/URL/HTML、访问数据库或调用模型。不能直接从 HTTP 绑定 AST。

未来需在同一授权事务中提供 `ApprovedPreview`：检查活动成员和 owner、已批准记录/审阅版本/成功 proposal、固定来源与最终 order，生成完整 block/claim AST。当前 renderer 不构成这条权限链，也没有 HTTP、runtime 下载、PDF 或完整简历导出能力。

文件固定显示标题“已确认内容编排稿”，以及“仅包含用户已确认内容的编排，不代表完整简历、无损转换或事实验证。”正文不改写、不填充经历、不静默截断。Block 内段落 keepNext 降低归属割裂；无法保证超长 block 不跨页，需后续实际 Word/LibreOffice 视觉验收。

## 安全与容量

- 五个固定 DOCX ZIP parts，固定 1980 UTC ZIP 时间，不含作者/用户元数据。仅内部文档和样式关系，没有宏、自动超链接、外部资源、HTML/对象或网络调用。
- UTF-8 + XML 1.0 字符校验，非法控制符拒绝。正文 XML escape，空格保留，tab/LF 使用专用 WordprocessingML 元素。含 CR/CRLF 暂明确返回 ErrLineEnding：尚未验证 Word 对其视觉呈现，不能以双换行或静默归一化改变原文。
- 200 blocks、200 段总数、每段 4000 Unicode code points、原文累计 1 MiB、XML与最终包各最多4 MiB；超限返回错误，不截断。与上层容量不一致时也应显式错误，不声称成功。
- 中文 East Asia 字体名称是客户端字体选择提示，不嵌入字体，不证明目标设备具有字体或分页正确。
- 纯文本中出现 URL 仍是文本，不生成 hyperlink 关系。

## 证据状态

只写代码与合成 readback 测试；gofmt、git diff --check 已执行。按父任务要求未编译/未运行测试。拟验收：deterministic package、五 parts 白名单、完整 XML 解析、中文/特殊字符/空白读回逐字相等、block 次序、非法输入与容量拒绝、无外链/宏。尚未实际 Word/LibreOffice 打开、截图/分页检查、下载或端到端验收。PDF 没有实现，不能用 DOCX 改扩展名冒充。

导出行尾失败使用固定 code `unsupported_line_endings`。已批准内容保留原值，导出失败绝不修改批准版本；不要求用户逐条手改文本。后续真实渲染验收后可扩展正确 CRLF 映射。
