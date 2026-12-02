> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# 批准内容服务端重建

`NewCareerApprovedPreviewRepository(db).ApprovedPreview(ctx, approvedID)` 是独立窄仓储能力，不属于公开 HTTP/service DTO。

一个 owned transaction 中检查当前活动成员、tenant+subject、已批准记录、成功 run、原审阅 revision、原 boundary、来源固定版本和 basis；从原 proposal + decisions 重建完整 block 内容，再逐项验证最终 order。拒绝 pending 决策或未确认 claim。没有任何客户端正文/order 参数。

返回 server-only `CareerApprovedPreview{Version,Groups,BlockOrder}`，所有字段 `json:"-"`。Groups 包含完整原有 claim/provenance，后续导出 service 必须仅提取 Value 并按已验证顺序构造 careerdocx AST；不得直接序列化来源证据/内部 ID/模型理由。它不是完整/无损简历，也不是事实验证。

后来边界或来源结构新 revision 不改旧批准内容。来源删除、composition 删除、成员撤权仍拒绝；出错不返回部分私有数据。返回对象仅是当前授权检查的结果，不能缓存并作为撤权后异步下载的永久授权。后续 HTTP/下载应在真实交付边界重新检查权限，并保持 no-store；本切片没有 HTTP、下载、模型或导出。

验证状态：gofmt、diff-check 完成；2 个真实 PG top-level 测试源码（历史稳定/本地返回对象修改不影响存储/防误序列化，跨scope/撤权/原件删除/草稿删除）待父任务统一执行。未自行编译或启动PG。
