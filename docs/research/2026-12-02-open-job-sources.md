# 岗位大全：开源项目与公开数据来源比较

核对日期：2026-12-02（Asia/Shanghai）。仅记录公开仓库、许可证、README、源码与来源元信息的只读研究。没有运行第三方采集器、登录招聘账号、调用招聘站签名或验证码，也没有复用仓库中的第三方服务 Key。

## 结论

优先复用 **ats-scrapers 发布的分来源岗位快照**，在现有 Node.js BFF 和 PostgreSQL 中建立本站公共岗位投影。无需引入整套 Python 爬虫、第三方求职账号或模型 Key。Vue 展示本站查询结果；用户明确加入时才复制 JD 到个人目标岗位和投递流程，后续改写、面试仍经 Pi SDK 使用本人 Key。

主 agent 已实际取得并核对官方 manifest。前一轮研究环境访问该地址曾被连接重置，这个限制已由主 agent 的成功下载复核解决；不能继续写成来源不可访问。取得 manifest 不等于已下载所有切片、校验全部数据或完成入库。

## 候选比较

最近提交日期按上海时间换算，维护情况是本次 GitHub 默认分支的快照，不代表采集质量保证。

| 项目 | 代码许可、最近提交 | 数据与依赖 | 对本项目的判断 |
| --- | --- | --- | --- |
| [ats-scrapers](https://github.com/kalil0321/ats-scrapers) | [MIT](https://github.com/kalil0321/ats-scrapers/blob/9672b1ca5a7efd38067076f268aa2554f98dafb9/LICENSE)，[2026-12-02 提交](https://github.com/kalil0321/ats-scrapers/commit/9672b1ca5a7efd38067076f268aa2554f98dafb9) | Python 库与免费快照分开；免费文件声明 CC0，无账号或 API Key；含飞书、北森、京东、字节等来源。付费托管 API 是另一项服务，README 当时仍列等待名单 | **首选快照 feed**。只读所选完整切片并校验，不执行 Moka 解码、飞书签名等采集逻辑 |
| [OpenHire](https://github.com/gzchenhao/openhire) | [MIT](https://github.com/gzchenhao/openhire/blob/main/LICENSE)，[2026-12-01 提交](https://github.com/gzchenhao/openhire/commit/3e233b0c5ad736a73fc1d2a65df4e3f17a2317fa) | Python/MCP、公共 SQLite 快照；偏 AI、智驾、具身智能，含部分中国企业。飞书与 BOSS 不直接采集，提供门户链接；部分企业背景增强另需自己的第三方 Key | 对照公共索引、首次/最近发现和状态设计；不把它当作中文全行业岗位库，数据使用条件不能由代码 MIT 自动推定 |
| [Hiring-Radar](https://github.com/simonlin1212/Hiring-Radar) | [MIT](https://github.com/simonlin1212/Hiring-Radar/blob/main/LICENSE)，[2026-10-12 提交](https://github.com/simonlin1212/Hiring-Radar/commit/dae32964f9c3b7289a85eac8693225e5248e7c82) | 中国门户目录与多 ATS 适配、JSON/SQLite/MCP；多数来源不需账号，部分海外来源需自己的 Key。公司名录另有 CC BY-SA 4.0 条件 | 可参考统一字段、增量存档和不完整同步语义；[使用边界](https://github.com/simonlin1212/Hiring-Radar#使用边界--合规)定位于本地研究，对公开聚合再分发另作限制，不直接搬运其岗位库 |
| [JobSpy](https://github.com/speedyapply/JobSpy) | [MIT](https://github.com/speedyapply/JobSpy/blob/main/LICENSE)，[2026-11-21 提交](https://github.com/speedyapply/JobSpy/commit/c1be997b61d6acefec8328f5f56c968ceef7e28a) | Python ≥3.10，源码版本 1.5.0；面向 LinkedIn、Indeed、Glassdoor 等网站，按运行结果生成数据，没有自带持续岗位库 | 海外招聘站的后续补充。未看到 BOSS、北森、Moka 等中文官网主覆盖，不作为首版主线 |

另看过 recruit-hub 与 JobWorthy：前者代码 MIT，但演示/研究数据与运营实例分开，不能当作完整获授权的实时 feed；后者代码 Apache-2.0，数据混合公开表格/招聘节点且文档带第三方抓取服务依赖，不采用其内置 Key 或登录采集路径。

## ats-scrapers 的来源与许可证据

- [官方 README](https://github.com/kalil0321/ats-scrapers/blob/9672b1ca5a7efd38067076f268aa2554f98dafb9/README.md)：区分代码库、免费每日文件和付费 API；末尾 License 段声明免费快照为 CC0 1.0。
- [代码 MIT LICENSE](https://github.com/kalil0321/ats-scrapers/blob/9672b1ca5a7efd38067076f268aa2554f98dafb9/LICENSE)。若复用实质代码，保留相应版权和许可文本。
- [岗位字段契约](https://github.com/kalil0321/ats-scrapers/blob/9672b1ca5a7efd38067076f268aa2554f98dafb9/docs/JOB_SCHEMA.md)：统一标识、地点、来源 URL、薪酬、分类、正文和时间字段，缺失字段允许为空。
- [官方 manifest](https://storage.stapply.ai/jobs/v1/manifest.json)、[数据浏览站](https://data.stapply.ai)、[发布方条款](https://www.stapply.ai/terms)。免费文件不需要模型 Key；本次未依赖付费搜索 API。

CC0 声明覆盖发布者持有的权利；README 同时说明岗位正文由雇主撰写。不能把它解释为所有雇主文字、标识、个人资料或后续原站采集行为均获得无限授权。本项目保留原站 URL、发布方、快照和同步时间，不复制上游品牌资产，不收集招聘者或求职者的个人信息；遇到来源使用条件变化应停用并复核。

## 已取得 manifest 的具体快照

本地研究副本为被 Git 忽略的 `.runtime/job-board-research/ats-manifest.json`，SHA-256 为 `9c3a67d82e38cbf9355b09293336f420c4477d2c3545c64a8c9c222f9f83ca79`。manifest 版本 `2.0`，`generated_at=2026-12-01T14:30:03.258193+00:00`，即上海时间 **2026-12-01 22:30:03**。

| 初期候选完整切片 | manifest 报告行数 | 报告有岗位企业数 | CSV 字节数 | 官方下载地址 |
| --- | ---: | ---: | ---: | --- |
| feishu_hire | 29,528 | 344 | 54,689,766 | [CSV](https://storage.stapply.ai/jobs/v1/feishu_hire/jobs.csv) |
| jd | 1,452 | 1 | 2,737,510 | [CSV](https://storage.stapply.ai/jobs/v1/jd/jobs.csv) |
| bytedance | 1,303 | 1 | 5,079,078 | [CSV](https://storage.stapply.ai/jobs/v1/bytedance/jobs.csv) |
| beisen_legacy | 2,766 | 4 | 5,351,576 | [CSV](https://storage.stapply.ai/jobs/v1/beisen_legacy/jobs.csv) |

四个切片合计 **35,049 行、67,857,930 字节**，这是上游 manifest 当时报告的候选输入规模，**不是本站已入库量、去重后企业数或已核验在招量**。各源企业可能交叉，不能直接相加为本站企业总数。

主 agent 另已观察腾讯公开招聘来源报告 1,948 条，属于独立官网源而非上表 CC0 切片；应单独校验分页、记录获取时间和引用来源。两类输入合计约 3.7 万候选，也不提前显示成本站数量。

同一 manifest 的全量文件报告 8,700,343 行，CSV 为 34,709,102,107 字节，Parquet 为 4,825,738,255 字节。本项目不下载该全量文件；这些数值不能用作下一程的岗位总数。

## 接入边界与展示语义

以下是本项目实施选择，不是对职绘或上述项目后端的事实描述：

1. 来源切片 URL 来自已验证的 manifest，按大小和校验和检查后解析；完整性、解析或同步失败保留旧代，不把失败当作撤岗。
2. 公共目录查询无需 AI Key。加入个人流程才把用户确认的 JD 快照复制到私人目标岗位，并创建手动跟进记录，不联系招聘方，不发起模型调用。
3. 上游快照生成时间、岗位 `fetched_at` 和本站最后成功同步时间分别展示。下载聚合快照不等同逐条实时核验官网。
4. 发布时间不改成同步时间；薪资、经验、学历、地区等没有可靠字段时显示未注明。列表链接与岗位详情链接区分命名。
5. 仅完整可信快照可将缺席条目标为本轮未发现；不凭一次缺席宣称官网已关闭。当前收录、当前来源仍列出、企业、个人加入数均由本站 API 查询。
6. 个人导入回执按 owner 隔离；重复加入复用记录，快照更新不覆盖用户已确认的私人正文或投递阶段。

用户已明确这是个人项目，数据库操作全走本地，不依赖公司 opscli；主 agent 已获授权在现有 PostgreSQL 中执行新增三张表的迁移，无需另建数据库。此前准备阶段等待工具或审批的描述不再适用。

当前文档证明来源比较和 manifest 复核。迁移实际执行、切片校验、实际入库量、前后端流程与浏览器验收须以随后的实施记录为准。
