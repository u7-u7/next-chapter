> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# 完整提取文本 DOCX（原顺序）合同

状态：冻结建议，仅设计；未实现、未运行测试。基于 2075bbf85。

## 独立产品边界

导出当前有权访问的某一次成功私有提取输出的 **全部 Markdown 字符串，按原顺序、作为字面纯文本**。不是原 PDF/DOCX 的无损转换，不恢复图片、原布局、字体或提取时已丢失内容；不是批准优化稿，不证明事实正确。Markdown 标记仍为文本，不渲染链接或请求资源。既有“已确认内容编排稿”路由、renderer、警告不变：它本来就含已确认 locked groups，但不覆盖全部原提取文本。

固定标题：`完整提取文本（原顺序）`。
固定警告：`仅导出本次提取结果的全部文本，不代表原件、原布局或图片还原；未经事实验证，不是已批准优化稿。`
标题/警告与正文分开，不混入可校验的原文范围。客户端必须称“提取文本”，不称完整简历或完整原件。

## HTTP 与权威读取

- `GET /api/v1/career/extractions/:run_id/text.docx`，仅 canonical 非零 UUID；无 body/query，拒未知查询和空 `?`。
- 私有 web 主体、当前 active member 与 owner 隔离；API key 不可用。无新解析、模型、队列或业务写入，不读原文件/密钥。resume/file JD 都由服务端 persisted kind 判定；manual JD 没有提取 run，不能伪造。
- 成功返回 binary `application/vnd.openxmlformats-officedocument.wordprocessingml.document`，固定安全 attachment filename `extracted-source-text.docx`；`Cache-Control: private, no-store` / `X-Content-Type-Options: nosniff`。错误沿既有 JSON envelope，不发送附件头/部分 ZIP。
- 401/403 主体/权限；404 外部或已删来源/run/output；409 尚未成功或身份快照不一致；422 不支持字符/CR 或超过界限；失败不提供缓存下载，不降级为旧授权。

独立小接口（不扩展现 extraction worker interface，避免所有 mock 增加无关方法）：

```
CareerSourceTextRepository.Snapshot(ctx, runID) (*CareerSourceTextSnapshot, error)
CareerSourceTextExportService.DOCX(ctx, runID) ([]byte, error)
NewCareerSourceTextRepository(db)
NewCareerSourceTextExportService(repo)
```

Snapshot 是内部可信值、不从 HTTP 绑定：scope、document kind/ID、version ID、run ID、parser version、原文件 source SHA、精确 extracted text 及其服务端 SHA256。同一 owner-lock 事务内检查 live member、owned root、owned immutable file version、成功且有输出 run、run kind/document/version/source SHA 与 version 一致、owned output.run_id。source SHA 是原文件字节 SHA，**不是** text SHA。不调用 Get/List 的任务维护行为；不修改任务状态。旧历史 version 可导出但明确是该次提取，不暗换最新版。

服务先读取 snapshot、在内存渲染、再重新读取同一 run snapshot 并验证所有身份/pins/文本一致，检查 context 未取消后才返回。末次读删除/失权/变化必须丢弃生成字节。此为最终授权点，不声称能撤回最终核验后已经交付的字节；不持数据库事务跨 HTTP 网络传输。

## 独立 renderer 模式

在 careerdocx 新文件提供 `RenderSourceText(text string)`；仅复用安全 ZIP/XML 机械，不绕过原 approved Document 校验、不把 raw text 冒充 approved blocks。

- 精确保留有效 Unicode、组合字符、空格、连续/前后空行、tab、LF。禁止 trim、normalize、拆行后丢空串、Markdown 解析或隐式新增正文换行。
- 独立正文一个明确 XML 区段，LF 映射 `w:br`，tab 映射 `w:tab`，文字 `xml:space=preserve`，转义 `<>&`；空正文也可表示空输出，不虚构内容。
- CR/CRLF 明确拒绝 `unsupported_line_endings`，XML 不允许字符/非法 UTF-8 拒绝，不静默替换。普通合法 Unicode 不按职业内容过滤。
- 初始正文上限 1 MiB UTF-8、ZIP/展开 XML 上限各 4 MiB；先验输入再构造，超限完整失败而非截断。提取层允许更大输出不代表本格式支持任意大文本，UI明确此限制；保留既有原始下载/输出读取能力。
- 不生成外链 relationships、图片、宏、嵌入件或隐私元数据；固定安全包结构及确定性时间。此模式无 4000 rune/200 paragraph 人工编排稿限制。

## 验证与所有权分工建议

新增 types/interfaces、repository snapshot、service、handler、DI/route 各独立文件；router/provider 最小注册。不更改现 extraction worker、approved preview/reorder 语义。

1. renderer 合成 XML 解码正文，与输入逐字节比较：中文/emoji/组合字符、首尾 LF、多空行、tab、XML转义、Markdown链接字面值、空串；CR/非法字符/UTF8/边界失败，无外部 relationships；原 approved tests保持不变。
2. service 可控 renderer 在前后快照之间实际触发删除/撤权/替换文本，证明无 binary 返回；取消/超限同样无附件。
3. 真 PG repo：同租户 Bob、API key、失效会员、错误 kind/version/sourceSHA、failed/cancelled/no output 拒绝；成功历史 version 正确，不推进排队 run或改状态。
4. 实际 native PDF/DOCX → persisted extraction → HTTP下载，解码正文等于真实 output.Markdown，不 SQL 伪造解析输出；resume和job均覆盖。源/version/output删除后404；前后验证间真实删除拒绝。仅本地合成 fixture，不真实模型。
5. HTTP严格路径/query、固定 filename/MIME/no-store/nosniff、错误无 attachment。UI后续单独加入成功 run 入口，scope切换abort，失权清私文，不缓存payload或从失败恢复推测发送授权。

未完成范围：完整原件布局/图片、PDF导出、全原文语义 block 重排及完整优化简历。它们保留产品范围，本合同不宣称已完成。
