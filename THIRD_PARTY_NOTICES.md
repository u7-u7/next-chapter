# 第三方来源与许可

- **Pi SDK**：`@earendil-works/pi-agent-core`、`@earendil-works/pi-ai`，来自 [badlogic/pi-mono](https://github.com/badlogic/pi-mono)，各包的许可保留于其 npm 分发中。本项目使用独立 Agent 与显式个人 API Key，不包含 Coding Agent 的终端/文件系统工具。
- **WeKnora Career**：外部资料服务依赖 [u7-u7/weknora-career](https://github.com/u7-u7/weknora-career)，基于 [Tencent/WeKnora](https://github.com/Tencent/WeKnora)，MIT 许可。完整后端与前端未复制进本仓库。`integrations/reader-macos.patch` 为该后端的局部兼容补丁，原许可附于 [integrations/WEKNORA_LICENSE](integrations/WEKNORA_LICENSE)。
- **Noto Sans SC / Noto Serif SC**：Web 预览与 PDF/DOCX 导出嵌入的中文字体，SIL Open Font License 1.1，原许可和来源说明保留于 [server/assets/fonts](server/assets/fonts)。
- **界面参考**：[Claude 风格分析](https://getdesign.md/claude/design-md)、[DrawOffer](https://www.drawoffer.com/assistant)、[CodeCV](https://codecv.top)。本项目独立实现界面与交互，没有复制这些产品的标识或前端资源。
- **配置交互参考**：[CC Switch](https://github.com/farion1231/cc-switch) 的服务商预设与 Key 管理方式；未复制其运行代码。

其他运行依赖的版本与许可证以 `package-lock.json` 和对应 npm 包为准。

模板目录名称、标签和原站链接参考 [CodeCV 公开目录](https://www.codecvcv.com/jianlimoban)（2026-12-01，114 条）。目录元数据不包含其模板源码、缩略图、示例简历或使用人数；本项目的 10 套排版、预览和导出实现独立维护，目录方向可映射到同一版式。
