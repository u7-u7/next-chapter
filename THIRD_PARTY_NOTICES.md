# 第三方来源与许可

- **Pi SDK**：`@earendil-works/pi-agent-core`、`@earendil-works/pi-ai`，来自 [badlogic/pi-mono](https://github.com/badlogic/pi-mono)，各包的许可保留于其 npm 分发中。本项目使用独立 Agent 与显式个人 API Key，不包含 Coding Agent 的终端/文件系统工具。
- **WeKnora Career**：仓内 [vendor/weknora-career](vendor/weknora-career) 提供基于 [Tencent/WeKnora](https://github.com/Tencent/WeKnora) 的 Career 后端。导入版本及本地补丁记录于[源码清单](vendor/weknora-career/NEXT_CHAPTER_SNAPSHOT.json)。后端附有[原始许可](vendor/weknora-career/LICENSE)、[第三方声明](vendor/weknora-career/THIRD_PARTY_NOTICES.md)和[组件许可](vendor/weknora-career/licenses)。其中主体使用 MIT，各组件遵循各自条款，包括 MPL、Apache 等。根目录 MIT 许可适用于下一程原创代码。
- **Noto Sans SC / Noto Serif SC**：Web 预览与 PDF/DOCX 导出嵌入的中文字体，SIL Open Font License 1.1，原许可和来源说明保留于 [server/assets/fonts](server/assets/fonts)。
- **界面参考**：[Claude 风格分析](https://getdesign.md/claude/design-md)、[DrawOffer](https://www.drawoffer.com/assistant)、[CodeCV](https://codecv.top)。本项目独立实现界面与交互，没有复制这些产品的标识或前端资源。
- **配置交互参考**：[CC Switch](https://github.com/farion1231/cc-switch) 的服务商预设与 Key 管理方式；未复制其运行代码。
- **Stapply / ats-scrapers 免费岗位快照**：使用 [ats-scrapers](https://github.com/kalil0321/ats-scrapers) 发布的飞书招聘、京东、字节跳动、Apple、Google、北森新旧站、Moka 及用友大易（WinTalent/Hotjob）分源文件与 Moka 企业名录；[README 的 License 声明](https://github.com/kalil0321/ats-scrapers/blob/9672b1ca5a7efd38067076f268aa2554f98dafb9/README.md#license)将免费快照按 CC0 1.0 提供，仅覆盖 Stapply 持有的权利，岗位原文由雇主创作。保留原站链接与来源时间；不将整个来源库或雇主标识统一宣称为本项目所有。其采集器代码另为 [MIT](https://github.com/kalil0321/ats-scrapers/blob/9672b1ca5a7efd38067076f268aa2554f98dafb9/LICENSE)，本项目不部署该 Python 采集器。发布方[条款](https://www.stapply.ai/terms)与[来源比较记录](docs/research/2026-12-02-open-job-sources.md)可进一步核对。
- **腾讯公开招聘来源**：[腾讯招聘](https://careers.tencent.com)的公开岗位接口，独立于上述 CC0 快照。原岗位说明、标识与投递流程属于原发布方，未见其声明开放数据许可；本项目保留原站引用，不代表腾讯合作或授权，也不调用登录、签名、验证码或投递接口。
- **csv-parse 7.0.3**：[adaltas/node-csv](https://github.com/adaltas/node-csv)，MIT，Copyright © 2010 Adaltas；用于按流解析岗位 CSV。已核对安装包的 `package.json` 与 `LICENSE`，许可文本保留在 npm 分发包中。
- **html-to-text 10.0.1**：[html-to-text/node-html-to-text](https://github.com/html-to-text/node-html-to-text)，MIT，包含 werk85（2012–2019）及 KillyMXI（2020–2026）的版权声明；用于把来源 HTML 转为纯文本。已核对安装包的 `package.json` 与 `LICENSE`，许可文本保留在 npm 分发包中。

国内城市筛选使用 [modood 行政区划快照](https://github.com/modood/Administrative-divisions-of-China/tree/c49d495b40ac73eb1a66f6eeae5f8fd10696f035)中的省、市、区县关系，数据截至 2023-06-30，用于解释招聘来源中的地址写法。仓库附有[固定版本与摘要](server/assets/geography/SOURCE.json)及[原 WTFPL 许可](server/assets/geography/LICENSE-modood.txt)。

其他运行依赖的版本与许可证以 `package-lock.json` 和对应 npm 包为准。

模板目录名称、标签和原站链接参考 [CodeCV 公开目录](https://www.codecvcv.com/jianlimoban)（2026-12-01，114 条）。目录元数据不包含其模板源码、缩略图、示例简历或使用人数；本项目的 10 套排版、预览和导出实现独立维护，目录方向可映射到同一版式。

- **[web-push](https://github.com/web-push-libs/web-push)** 提供 Web Push 签名与加密，使用未修改的 npm 包，MPL-2.0。
- **雇主公开岗位** 通过 Greenhouse 和 SmartRecruiters 读取。岗位内容属于原发布方，保留原始链接，详见[来源说明](docs/SOURCES.md)。
