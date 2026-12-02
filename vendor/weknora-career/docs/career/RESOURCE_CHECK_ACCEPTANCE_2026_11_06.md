# 路线资源地址：实际网络与浏览器验收

本次基于 Draft #40 的 `bb3f3320426e37846ab6e3e8a576b5715b199cef`，设计提交 `7e23d5e0e`。属于第 6 项的资源 URL 核验增量，不代表真实模型路线或全产品完成。账号、职业目标和计划为 **SYNTHETIC**；公开文档请求实际经过正式 API/service/checker 的 DNS、TLS 和 HTTP。

## 范围与实际环境

- 新增独立默认关闭的 `career_roadmap_resources` 配置；不因路线/面试模型启用而自动访问资源。
- 仅本人当前保存的任务/seed 资源，单独明确同意后逐条核验。服务端重建 URL，拒 caller URL/owner/headers/body；前后复核本人访问、修订和具体资源。
- 结果只在本页内存显示检查时间与可达性；不写路线、进度、模型预算、历史或资源的 `unverified` 标记。重新主动核验是新的访问，不承诺 exactly-once。
- 复用既有本地 PostgreSQL 版本 169 clean，无新库/表/迁移。API18136、Vite16199、Redis6415/DB11，仅 loopback 暴露测试应用。
- 检查器严格公网 HTTPS/443、8 秒网络总期限/10 秒 service 总期限/3 次跳转。实际模型 fixture 计数和模型预留次数均不增加。

完整接口、网络规则和限制见 [ROADMAP_RESOURCE_CHECKS.md](ROADMAP_RESOURCE_CHECKS.md)。

## 默认关闭与真实 JWT/API

先以缺失资源检查配置的最终二进制启动，保存带 5 个资源的人工合成计划：本人能力返回 disabled，明确检查返回 503，跨本人能力读取 404。没有资源网络请求。

再仅启用资源检查配置并重启该专用测试实例。把预期不存在的路径改为公开可解析的 RFC 站点并显式保存到修订 2。以下检查均用同一最终二进制和正式身份验证：

| 保存的资源 | 实际结果 | 说明 |
|---|---|---|
| `https://go.dev/doc/` | blocked / method none | 当前本机 DNS 将此域名解析到非公网地址；没有豁免或改网络设置，不能据此称官网失效 |
| `https://www.rfc-editor.org/rfc/rfc9110.html` | HEAD 200 / reachable | 实际公网 TLS/HTTP，0 跳转，约 0.733s |
| 同站 `/rfc/SYNTHETIC_NONEXISTENT_CAREER_RESOURCE_20261106.html` | HEAD 404 / not_found | 实际不存在路径，0 跳转，约 0.699s |
| `https://127.0.0.1/` | blocked / method none | 模型端点的 loopback 白名单不能豁免资源检查 |
| `https://go.dev:8443/doc/` | blocked / method none | 非允许端口在请求前拒绝 |

同时通过：启用须显式配置、跨本人 POST 404、过期修订 409、未选同意 422、caller URL 注入 422、越界资源下标 422。5 次 API 检查后计划 JSON、修订、事件和进度精确不变，资源仍 unverified。没有新增模型请求。

这些是此刻/此环境的观测。公网网站、证书或 DNS 后续可变化，地址 200 不证明课程有效、无需登录或页面内容正确；未通过的网络结果保留，没有换成成功示例。

## 真实登录页面

1. 实际登录专用合成账号，读取保存的修订 2。能力读取和资源选择不自动核验；独立 checkbox 初始未选，核验按钮禁用。[明确网址和授权](evidence/resource-checks/01-explicit-url-consent.png)
2. 选择公开 RFC 文档，明确同意并检查一次；页面显示实际 HEAD200、服务端时间、0 跳转和站点。成功后同意重新清空。[200结果](evidence/resource-checks/02-reachable-200.png)
3. 对同一选中资源再次明确授权，在进行中点击“停止本页核验”。页面显示已中断及可能已访问；旧结果清除。待原请求时间窗口经过，成功结果没有晚到回填。取消不证明站点未收到请求。[主动停止](evidence/resource-checks/03-stopped-no-late-result.png)
4. 显式只读刷新能力，切换预期不存在的 RFC 路径，同意重新为空；再次单独同意后显示实际 404。[404结果](evidence/resource-checks/04-not-found-404.png)
5. 切换 loopback，旧结果与同意清除；单独检查显示安全阻断、尚未发出 HTTP、0 跳转，无 HTTP 状态码或危险目标 origin。[阻断全页](evidence/resource-checks/05-policy-blocked.png)、[目标与结果概览](evidence/resource-checks/06-policy-overview.png)
6. 刷新页面、重新选择该计划，结果区域 0 个、同意 checkbox 0 个、选择回到占位项；没有自动补回历史核验结果。计划仍修订 2、0/1 完成，正文/资源/进度与检查前精确一致。

浏览器共 4 次明确触发检查（200、取消、404、阻断）。实际公开站点是否收到取消请求无法追溯，因此不报精确远端收件总数。模型 fixture 计数始终 4，界面从服务器重新读取的 UTC 模型预留次数始终 50；本增量新增模型调用/预留均为 0。

## 自动检查与审查

| 检查 | 最终实际结果 |
|---|---|
| transport + roadmap domain 完整 `-race` | 24 顶层 PASS / 0失败/跳过（7 transport + 17 domain） |
| roadmap handler/service/router/container `-race` | 27 顶层 PASS / 0失败/跳过，含 8 项资源 service 编排测试 |
| 既有路线模型协议完整 `-race` | 通过；旧 nil/seed 协议与提案校验回归保持，无跳过分支 |
| 完整 config 回归 | 通过，0.586s |
| 最终 6 个路线前端测试文件 | 67 PASS / 0失败/跳过，992ms |
| 最终完整前端 type-check | 通过 |
| 最终生产 build | 通过，7092 modules / 22.69s，既有大 chunk 提示 |
| 受影响 Go vet / gofmt / diff-check / API build | 通过；Go linker 既有 duplicate `-lc++` 提示 |

网络受控测试包括真实 TLS 服务端、证书/主机名校验、混合 DNS 全答案、固定 IP 防重绑定（HEAD/GET 同 pin）、白名单不豁免私网、IDNA/大小写/默认443/IPv6规范 origin、拒非公网与混淆地址、3跳/危险跳转、超大 header、HEAD405/501 的 Range GET 回退不读正文、断连/超时/取消、非法 HTTP999。没有生产测试例外或公网规则降级。

编排/界面覆盖前后删除/成员撤销/修订和精确资源变化、坏 checker 反射阻断、跨实例每人1/进程8上限及释放、取消与晚到、选中/修订/身份变化清理。HTTP严格 union、早期私有缓存头、机器 key 拒绝和配置独立性通过。共享 Axios 认证刷新不会自动重放这个 POST；GET 能力读取仍沿现有登录恢复。

初次父级跨包编译与 transport 正在增加 import 的编辑重叠，产生临时 importcfg 编译失败；冻结源码后最终相同范围、竞态回归、vet 和应用构建通过，该次失败没有计入通过。本轮没有重跑未改动仓储的全 Career PostgreSQL suite；正式 API 使用的是真实既有本地库。

只读交叉审查未发现新增已确认问题。机器观测见 [resource-check-results.json](evidence/resource-check-results.json)。

## 未完成范围

仅检查时间点的地址可达性，不是持续监控、资源内容审核或恶意内容检测。部署缺乏公网解析时会拒绝，不能为使用便利绕过私网规则。更多公网网站兼容、分布式额度、完整手机/键盘/故障矩阵、容器/备份恢复及真实模型路线质量仍需后续验收；十模块目标保持未完成。父 #40 的远端检查曾因账户 billing/spending limit 未启动，本增量 CI 必须按自己的准确 SHA 另核对。
