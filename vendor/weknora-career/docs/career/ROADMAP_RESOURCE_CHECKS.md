# 路线资源即时地址核验

此能力核验**检查当时的 HTTP 可达性**，不验证课程质量、内容相关性、无需登录、恶意内容或学习效果。不会改变路线的 `resource_verification: "unverified"`，不改任务、打卡、模型提案或不可变历史。

## 用户动作与接口

已保存的最新路线（含零任务目标草稿）可选择单个任务资源或初始 seed 资源。显示精确 URL 后，用户单独勾选本次地址访问并点击核验。不自动访问全部资源、不定时扫描、不自动重试。再次主动检查会再次请求；它没有持久化幂等回执，不能声称外部请求只发送一次。

所有路径在 `/api/v1/career` 下，要求本人、活跃精确成员及来源可读，响应不可缓存：

| 方法 | 路径 | 输入/作用 |
|---|---|---|
| GET | `/roadmaps/:roadmap_id/resource-check-capabilities` | 唯一 query `expected_revision`，1–1000 的规范十进制；授权当前路线后读取部署能力 |
| POST | `/roadmaps/:roadmap_id/resource-checks` | 仅 `expected_revision`、`selection`、`explicit_confirm:true`；核验所选已保存资源 |

selection 严格二选一：

```json
{"kind":"task","task_id":"canonical-nonzero-uuid","resource_index":0}
```

```json
{"kind":"generation_seed","resource_index":0}
```

下标从 0 开始，须存在于该已保存修订，最多 4。不接受 caller URL、owner、请求 headers、Cookie、凭据或抓取正文。空/未知字段、混合 union、null、重复 JSON 键均拒绝；跨本人访问与不存在同为 404。历史快照不能直接作为当前检查依据。

能力返回绑定的 `roadmap_id` / `revision`、`available`、`reason`（禁用为 `disabled`）、`timeout_seconds:8`、`max_redirects:3`、`scope:"reachability_only"`。

检查结果返回相同绑定和 selection、服务端重建的 resource `{title,url}`、`status`、`method`（none/HEAD/GET）、可选 `http_status`、`redirect_count`、可选 `final_origin`、服务器 UTC `checked_at`、相同 scope。final_origin 只为通过检查的规范 HTTPS origin，无用户名、路径、查询、fragment；跳转阻断不回显危险目标。没有响应正文、原始错误或远端响应头。

| status | 含义 |
|---|---|
| reachable | 收到 2xx；不代表资源质量、内容完整或无需登录 |
| not_found | 收到 404/410 |
| access_restricted | 收到 401/403/407/451；可能为登录、权限或站点限制 |
| rate_limited | 429，不能据此断言地址失效 |
| server_error / http_error | 站点错误或其他不能确认可用的 HTTP 响应 |
| blocked | URL、目标端口、部署规则或 DNS 公网规则阻止访问 |
| redirect_limit | 超过 3 次允许跳转 |
| timeout / network_error / tls_error | 超时、网络异常或 TLS 验证失败，不等于资源不存在 |
| cancelled | 网络检查取消，不保证站点尚未收到请求 |

忙请求立即 429，不排队。部署禁用或无法信任内部 checker 结果返回 503。修订/资源变更返回 409。授权删除/失效后不发布结果；整个请求取消或超时而无法完成后授权时返回 408。未取得回执不能推断未访问，客户端不自动重放 POST（包括共享认证刷新拦截器）。

## 网络保护与部署

独立配置默认关闭，路线/面试模型开关不会开启它：

```yaml
career_roadmap_resources:
  enabled: true
```

网络总期限 8 秒，整个 service 含前后授权最多 10 秒。每进程同时最多 8 个检查，同一本人同时最多 1 个；这些是进程有界并发保护，不是分布式限流或计费额度。检查前后沿现有 repository `Get` 授权并核对当前修订与资源；访问期间删除、成员撤销或计划修改不能借旧响应进入页面。

仅 HTTPS/443，最多 3 跳；每跳独立验证 URL 与所有 DNS 答案并直拨验证过的公网 IP，TLS 使用原主机名并正常验证证书。复用原生公网地址分类和部署 whitelist-only 名称限制，但 `SSRF_WHITELIST`、系统代理或专用模型端点例外不能放行私网。无生产 localhost 例外、无可配置测试 dialer。DNS 固定后 HEAD/GET 回退复用同一目标 IP，不通过第二次解析连接。

HEAD 优先，仅站点返回 405/501 时作单次 `Range: bytes=0-0` GET 回退；响应头限制 16 KiB，收到 header 后关闭，不在应用读取正文。禁止连接复用、代理继承、Cookie、Authorization、Referer 和响应正文缓存。站点可以忽略 Range，TLS/内核也可能收到部分数据，因此不能宣传零字节网络传输。参见 [HTTP HEAD 语义](https://www.rfc-editor.org/rfc/rfc9110.html#section-9.3.2) 和 [Go HTTP transport 文档](https://pkg.go.dev/net/http#Transport)。

本次无数据库/表/迁移，结果只在当前页面内存，刷新、切换选择、修订或身份变化会清除。检查结果没有永久或自动续期有效性；不附着于历史快照，也不作为模型学习/记忆事实。取消可停止本地等待，不能撤回站点已经接收的请求。
