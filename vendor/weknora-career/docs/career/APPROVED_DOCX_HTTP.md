> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# 私有已确认内容编排稿 DOCX 下载

GET /api/v1/career/approved-versions/:approved_id/export.docx

只接受 canonical UUID 路径；唯一允许单个 `expected_operation=rewrite` 且须匹配文字改写批准版本，默认编排下载不传该参数。未知/重复/空值及空问号拒绝。身份来自当前私有 Web 用户；机器 API key 不可使用。成功为 OOXML DOCX MIME，固定 ASCII attachment 文件名 approved-content-ordering.docx，no-store、nosniff。所有内容先在内存完成，4 MiB 输出上限；不写文件或公开对象。

服务先在仓库授权事务中读取 ApprovedPreview，核对当前 owner、批准版本、完整 block 顺序和 confirmed claims；仅将各 claim.Value 原样投影为段落。不会包含 JD、证据、来源 ID、模型解释或内部元数据。渲染结束后重新读取已授权快照并比对版本、顺序、内容；撤权、删除、快照变化或取消均不返回文件字节。不持数据库锁跨 HTTP 网络发送；最终检查之后与网络传输之间仍有不可消除的竞态，不能撤回已下载副本。

固定标题“已确认内容编排稿”及范围说明来自 renderer，不宣称完整简历、无损转换或事实核验。CR/CRLF 原文不被偷偷改写；返回 422，reason=unsupported_line_endings。其它渲染输入/大小错误安全返回 422；内部错误不回显原文或数据库异常。

下载本身不调用模型或访问外部资源。renderer、service/HTTP及正常批准/浏览器下载的实际范围见[验收台账](ACCEPTANCE_STATUS.md)；新增完整章节合成长简历的正文/空白、分页视觉、冷重启和来源删除证据见[174导出验收](APPROVED_FULL_RESUME_174_ACCEPTANCE_2026_11_15.md)。合成排序不证明真实模型改写或实际简历质量，纯renderer测试也不代替端到端证据。

新排版 PDF 的独立路由与格式边界见 [PDF 契约](APPROVED_PDF_HTTP.md)。DOCX 的 MIME、文件名、内容映射和授权语义保持不变。

浏览器收到有效 DOCX 后，会使用相同批准版本和操作再次核对元数据权限，再启动本地下载。
详见[迟到响应验收](APPROVED_EXPORT_RECHECK_ACCEPTANCE_2026_11_19.md)。
