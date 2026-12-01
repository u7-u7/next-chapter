# 中文导出字体

`NotoSansSC-Regular.ttf` 是 Noto Sans SC 的固定 Regular 字重，用于 PDF 和 DOCX 嵌入。字体与许可证随项目分发，运行时不读取操作系统字体目录。

- 上游字体项目：[notofonts/noto-cjk](https://github.com/notofonts/noto-cjk)。
- 来源为现有本地 Noto Sans SC variable TrueType 字体；使用 fonttools 将 `wght` 固定为 400，其他字形完整保留，没有按某次用户内容做字体子集。
- 原字体默认字重为 Thin 100；固定为 Regular 可避免文档正文过细。
- 许可证和版权声明见同目录 `OFL.txt`。字体不是单独售卖的产品。

重新生成时使用 `fontTools.varLib.instancer.instantiateVariableFont(font, {'wght': 400}, updateFontNames=True)`。fonttools 是资产生成工具，不是此项目的运行依赖。

## 模板字体与 Web 预览

`NotoSerifSC-Regular.ttf` 为 Noto Serif SC 的固定 Regular 字重，来源为 Google Fonts 的 Noto Serif SC variable TrueType 字体；固定 `wght=400`，保留完整字符映射。原许可见 `NotoSerifSC-OFL.txt`。

同目录两份 `.woff2` 仅为对应 Regular TTF 的无损 Web 容器转换，供浏览器模板预览使用。生成工具为 fonttools 与 Brotli，不是运行时依赖。转换前后完整 cmap 相同（Sans 30,890、Serif 30,928 码点），未按测试内容裁掉中文。PDF/DOCX 继续使用 TTF，PDFKit 在生成文件时嵌入实际用到的字形子集。
