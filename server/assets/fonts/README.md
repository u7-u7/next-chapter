# 中文导出字体

`NotoSansSC-Regular.ttf` 是 Noto Sans SC 的固定 Regular 字重，用于 PDF 和 DOCX 嵌入。字体与许可证随项目分发，运行时不读取操作系统字体目录。

- 上游字体项目：[notofonts/noto-cjk](https://github.com/notofonts/noto-cjk)。
- 来源为现有本地 Noto Sans SC variable TrueType 字体；使用 fonttools 将 `wght` 固定为 400，其他字形完整保留，没有按某次用户内容做字体子集。
- 原字体默认字重为 Thin 100；固定为 Regular 可避免文档正文过细。
- 许可证和版权声明见同目录 `OFL.txt`。字体不是单独售卖的产品。

重新生成时使用 `fontTools.varLib.instancer.instantiateVariableFont(font, {'wght': 400}, updateFontNames=True)`。fonttools 是资产生成工具，不是此项目的运行依赖。
