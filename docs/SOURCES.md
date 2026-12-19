# 岗位目录的公开来源

完整的 16 个来源、同步命令、实测数量和排错步骤见[岗位大全使用指南](JOBS.md)。

在仓库根目录列出所有来源，先选一两个同步，再打开「岗位大全」。公开目录由同一部署的账号共享。同步不需要简历、账号 Cookie 或模型密钥。岗位可能在同步后变更，请在投递前核对原站。

```sh
python3 scripts/local.py jobs --list-sources
python3 scripts/local.py jobs --source hmgroup --source interikea
python3 scripts/local.py jobs --status
```

已安装 Node.js 24 和项目依赖的开发者可以用 `npm run jobs:sync -- --verify-only --source duolingo` 读取和解析公开来源，不写数据库。验证命令报告原始快照条数，页面只展示符合[国内工作地点规则](../server/src/opportunities/china.ts)的记录。定时任务的轻量组合可选 `stapply-jd,riotgames,duolingo,hmgroup`，建议按天同步。

## 本轮新增的八个来源

2026 年 12 月 14 日按实际公开响应完成只读验证。Apple、Google 使用发布方 12 月 13 日的快照并核对 SHA-256。以下为单次读取的记录数，包含待核实岗位，未做跨来源合并。

| 来源 ID | 公开入口 | 读取条数 | 符合地点规则 | 内容 |
| --- | --- | ---: | ---: | --- |
| `stapply-apple` | [Apple](https://jobs.apple.com/) | 5310 | 542 | 零售、硬件、工程等岗位，含实习 |
| `stapply-google` | [Google](https://www.google.com/about/careers/applications/jobs/results/) | 2787 | 71 | 技术、商业等岗位，含实习 |
| `riotgames` | [Riot Games](https://www.riotgames.com/en/work-with-us/jobs) | 194 | 58 | 雇主发布的岗位正文 |
| `duolingo` | [Duolingo](https://careers.duolingo.com/jobs) | 61 | 7 | 雇主发布的岗位正文 |
| `bosch` | [博世](https://careers.smartrecruiters.com/BoschGroup) | 1373 | 1368 | 公开摘要，包含制造业、校招和实习，完整要求见原站 |
| `hmgroup` | [H&M Group](https://careers.smartrecruiters.com/HMGroup) | 8 | 8 | 岗位职责与要求，含实习 |
| `interikea` | [Inter IKEA Group](https://careers.smartrecruiters.com/InterIKEAGroup) | 14 | 14 | 岗位职责与要求，含实习 |
| `western-digital` | [西部数据](https://careers.smartrecruiters.com/WesternDigital) | 32 | 32 | 岗位职责与要求，含应届岗位 |

## 模块与边界

- [来源注册表](../server/src/opportunities/sources.ts) 集中登记来源、说明、入口和读取方法。新增两份 [Stapply 快照](https://storage.stapply.ai/jobs/v1/manifest.json) 复用 CSV 流式校验。发布方声明 CC0 仅覆盖其持有的权利，岗位原文由雇主创作，详见[来源说明](research/2026-12-02-open-job-sources.md)。
- [雇主接口适配](../server/src/opportunities/source-employers.ts) 参考了 [ATS Job Feed Recipes](https://github.com/HwangByeongSeon/ats-job-feed-recipes) 的读取方式，按 [Greenhouse Job Board API](https://developers.greenhouse.io/job-board.html) 与 [SmartRecruiters 公开职位接口](https://developers.smartrecruiters.com/reference/v1listpostings) 独立实现。公开读取不代表雇主授予再发布许可。使用方应核对各站条款，尊重原作者权利。
- [请求策略](../server/src/opportunities/source-policy.ts) 限定 HTTPS 接口、企业、参数、页数和大小。禁止重定向。SmartRecruiters 每页 100 条，最多 40 页，仅接受公开的中国区岗位。博世只读取摘要，避免逐条请求上千份详情。其他三家每次最多读取 60 份详情，按核验后的数字 ID 构造请求，不跟随响应提供的链接。详情失败或超限会保留旧目录。
- 同一来源按原始岗位 ID 去重。空结果、重复记录、无效字段、数量异常或多页首屏变化都不能触发旧岗位下架。不同来源仍保留各自的投递入口。岗位类别优先使用明确字段与标题，应届和实习不按年份推断。
- 旧渠道 Moka 与北森在 12 月 13 日的清单分别达到 137,270,430 字节和 222,368 条，已经超过先前限制。仅将 Moka 独立文件预算调到 144 MiB、北森独立行数调到 240,000，保留先落盘校验再流式解析和全局 250,000 行限制。建议按需分批同步大渠道。
