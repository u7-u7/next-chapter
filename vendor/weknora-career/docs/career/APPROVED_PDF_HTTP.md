# 私有已确认内容的新排版 PDF 导出

`GET /api/v1/career/approved-versions/:approved_id/export.pdf`

复用 [DOCX 授权流程](APPROVED_DOCX_HTTP.md)，只接受 canonical UUID 路径；唯一允许的 query 是单个 `expected_operation=rewrite`，
且必须匹配改写批准版本；默认编排下载不传该参数。未知/重复/空值及空问号拒绝。
使用当前 Web 用户与有效租户成员身份。
仅投影该不可变批准版本的完整 confirmed claim.Value 和批准块顺序。
不读取原文件进行转换，不调用模型，不获取远程字体、图片、HTML 或链接。

成功返回 `application/pdf`，固定 ASCII attachment 文件名
`approved-content-new-layout.pdf`，`Cache-Control: no-store` 与 `nosniff`。
所有内容先在内存生成，最终授权复核成功后才发送任何文件字节或 attachment
头。复核版本、顺序、内容、有效身份；删除来源、撤权、取消或冲突不返回 PDF。
最终授权检查和网络发送之间仍有竞态，不能撤回已下载副本。

## 排版与格式边界

- A4 新排版，18 mm 左右页边距，内嵌 Career Sans SC 字体，正文 11 pt，页脚页码。
- 固定标题与范围说明；仅导出已确认编排内容，不宣称完整简历或事实核验，
  不还原原文件版式，不自动新增经历或语义小标题。
- 按字形宽度计算换行与分页；显式 LF 保留布局换行，TAB 为四个布局空格。
  批准存储值保持不变；视觉换行不承诺提取文本的空白字节与原文一致。
- 混排只在切入拉丁词时回退到词首，避免中文整行退回遥远的英文空格；
  自动断行避开常见行首闭标点和行尾开标点。显式输入本身以标点起止或全为标点时，
  仍优先保留批准字符并保证进展，不宣称完整 Unicode/专业出版排版规则。
- 预计算段落断行，避免可满足的跨页单行正文碎片；空行原样参与布局，
  不作为第二条可见正文。极长显式空行等无法满足的输入仍保留并有界前进；
  主动换页与自动换页共用 100 页上限，不返回前 100 页截断件。
- 保留各换行边界字符。fpdf v0.12.0 的 MultiCell/SplitText 会将部分行尾汉字
  当作空格消耗，因此本实现使用逐 rune 的宽度布局与 CellFormat 写出。
- 共享 DOCX 的输入限制：最多 200 块、200 段、每段 4,000 rune、总输入 1 MiB；
  PDF 最多 100 页、输出 4 MiB。任何超限拒绝整个文件，不返回截断 PDF。
- 当前嵌入字体与 fpdf cmap 仅支持实际存在的 BMP 字形。emoji、补充平面汉字
  或其他缺失字形返回 422，`reason=unsupported_pdf_character`，不静默替换。
  合法 Unicode 原文仍可使用 DOCX；不为导出失败改动已批准内容。
- CR/CRLF 依照现有契约返回 422，`reason=unsupported_line_endings`。
  其它格式/容量错误安全返回 422；内部错误不回显原文。

前端显式下载按钮分别校验 PDF/DOCX MIME、非空和 4 MiB 大小；版本、身份或
作用域切换、卸载时取消待处理下载并回收对象 URL。收到有效二进制后，通过同一
批准版本的授权元数据 GET 再核对一次，成功后才创建本地下载。若授权已变化或
无法核实，浏览器不会交付文件。后一项检查与本地保存之间仍有时间差。
见[浏览器迟到响应验收](APPROVED_EXPORT_RECHECK_ACCEPTANCE_2026_11_19.md)。

## 验证范围

纯 renderer 回归使用独立 pypdf 校验：真实中文两页输出、批准字符与顺序、
内嵌字体、A4、页码、无附件/动作/表单/链接；对比确定性输出、缺失字形与
100 页上限。共享服务回归覆盖两种格式在渲染后删除、撤权、内容/版本变化和
取消时不返回字节。现有原生解析/真实 PostgreSQL HTTP 集成扩展 PDF 路由、
历史批准绑定、无身份、同租户他人、错误租户、成员撤权和来源删除断言。

测试源码不等于已通过；当前实际命令与结果统一记录在
[验收台账](ACCEPTANCE_STATUS.md)。后续已补充[受控模型条件下的真实登录批准→下载、历史与删除验收](APPROVED_EXPORT_BROWSER_ACCEPTANCE_2026_11_05.md)。
真实模型质量、扫描件 OCR 和原版式还原仍不能由 renderer 或受控夹具推断为已验收。

2026-11-15新增[完整章节合成长简历174验收](APPROVED_FULL_RESUME_174_ACCEPTANCE_2026_11_15.md)：四页全部批准字符与ASCII空格严格核对、逐页视觉、实际断行/分页修复、缺字整份拒绝及六服务冷重启/删除。不是实际用户简历或真实模型质量。

已实际检查的合成排版样例（仅 renderer 证据，不是登录浏览器验收）：

![中文分页样例第 1 页](evidence/2026-11-04/approved-pdf-layout-page-1.png)

![中文分页样例第 2 页](evidence/2026-11-04/approved-pdf-layout-page-2.png)
