# 私有解析失败、超时与重试：浏览器验收

日期：2026-11-05。范围：合成资料的指定浏览器/API/真实原生 reader 回归；不是 OCR、真实模型质量、完整产品或干净部署完成声明。

## 实际环境

当前 Vite 16185 与本机 API 18108、现有 Redis/原有 career_acceptance PostgreSQL 验收库，
AUTO_MIGRATE=false。复用旧 Docker 私有 reader（career-private-docreader/v2）。没有新增库、
表或迁移，没有修改任务时间戳、解析状态或手工填充输出。

为从本机访问仅绑定容器 loopback 的 reader，使用鉴权 loopback 测试桥接，经现有 SSH
连接转发实际请求到该容器 127.0.0.1:15052。它不生成或修改解析响应；仅超时用例在
收到真实成功响应后暂缓返回 35 秒。健康探测每次都读取实际服务，不缓存“就绪”。错误
基础凭据返回 401。密钥及机器路径只在仓库外私有文件中，不进入此记录或夹具。

最初每请求启动 SSH/Docker 命令的桥接在主机繁忙时健康探测曾达 8.915 秒，应用按原
3 秒探测上限报告暂不可用，未创建任务。这不算执行超时通过。之后改为三个已鉴权的
持久 SSH 通道，探测实测约 5ms；没有放宽应用探测或执行时限。原请求安全重试后才
创建一条初始任务。桥接是测试设施，不是新的生产解析器或部署方案。

## 直接结果

全部文件为显式标记的合成数据；原件字节数/SHA-256 和最终结果见
[回归清单](evidence/reader-failure-results.json)。

| 用例 | 观察结果 | 没有冒充完成的内容 |
|---|---|---|
| 空 DOCX，0 bytes | 客户端明确拒绝 | 无原件、无任务、无 reader 请求 |
| PDF，10485761 bytes | 超过 10 MiB，客户端拒绝 | 显示大小可四舍五入，实际边界按 bytes；没有上传成功 |
| 非 ZIP 的损坏 DOCX | 服务端初检拒绝 | 没有保存成功行或解析请求 |
| 纯扫描 PDF | failed / needs_ocr，retryable=false，has_output=false | 没有调用 OCR、发布文本或显示检查入口 |
| 第一页文字、第二页扫描的 PDF | 同样 needs_ocr、无输出 | 没把第一页可读文字当作整份成功 |
| 加密 PDF | 原件可暂存，解析 invalid_file，非重试错误、无输出 | 不提供自动解密、替代文本或诊断 |
| 有 PDF 标头但内容损坏 | 解析 invalid_file、无输出 | 格式初检不被当作可完整解析 |
| 有效 DOCX 的真实响应延迟 | 尝试 1 timed_out / execution_timeout、无输出 | 不将响应迟到当作成功；没有修改服务端日期或期限 |

空/超限/损坏 DOCX 之后，重新读取的原件总数仍为原先 1 份，reader POST 数为 0。
扫描/混合/加密/损坏解析的输出接口与规则检查接口均返回 409。失败页没有文本结果或
诊断按钮，needs_ocr 和 invalid_file 不提供无意义的同文件重试。

## 超时、迟到结果与显式重试

- 有效 DOCX 的真实原生响应状态 200，桥接测得处理约 4.531 秒，再额外保留 35 秒；输入哈希与已上传夹具一致。
- 应用保持执行上限 30 秒，私有 HTTP 客户端原有超时 29 秒。尝试 1 开始 19:55:27，结束 19:55:56，服务端截止 19:55:57；它是依赖传输超时，不是“解析 CPU 已跑满 30 秒”的证明。
- 迟到响应返回后，尝试 1 仍 timed_out、has_output=false，输出/诊断均 409。桥接写入 socket 未报错不能证明客户端接受；以应用的持久状态与输出拒绝为准。
- 浏览器明确点击“创建重试尝试”后才生成尝试 2；19:58:35–19:58:38 实际成功，返回 70 个字符、2 个 Word 正文块。没有自动重试或覆盖尝试 1。
- 切回尝试 1，成功输出、检查入口均消失，不借用同一版本后来成功的文本。
- 再用新请求标识从尝试 1 创建重试，后端返回 409，历史仍为两条。成功输出对另一测试用户返回 404。

## 本轮修正

1. 不可解析文件的固定提示补充“可能已加密、损坏或格式不受支持”，引导确认可读原件后新增版本；不回显解析器异常，也不声称能自动解密。
2. 未知错误码仅查自身 allowlist；`__proto__`、constructor、toString 等继承属性返回固定未知提示。
3. 浏览器已知旧尝试存在后续记录时，禁用旧尝试的重试和派发入口，并引导选择后续记录；后台原有事务防分支规则继续是权威。没有为了修 UI 修改 DB 或放松后端规则。

## 可复验来源与检查

既有 `internal/infrastructure/careerparser/testdata/native_reader.py --fixture <kind>` 支持
scanned、mixed、encrypted、malformed、malformed_docx、empty、oversize、docx；输出到相应
后缀文件即可。PDF 内部生成时间可能改变文件哈希，清单固定的是本次实际字节，规则预期
不依赖时间。mixed 已加入既有直接原生和私有 HTTP Go 用例，未新增一套平行 parser。

- 指定直接原生 Go 测试：7 子场景通过，包括 mixed，0 失败/跳过；实际 docreader Python 参与，非返回夹具文本的 mock。
- 前端 462 项通过、0 失败/跳过；10 项主题约束与完整类型检查通过。新增历史父尝试不派发重试的用例，保留旧解析器/次数/非重试错误的独立检查。
- parser 包 vet 通过。macOS 私有 HTTP 隔离服务套件本轮未完整运行；新增 mixed HTTP 场景交给本提交的 Linux CI，不能混称已在本机通过。
- 首次标准构建在未改动的 AgentEmbedChannelPanel Less worker 处 timed-out；仓库构建配置未改。[官方支持的 CSS 主线程模式](https://v7.vite.dev/config/shared-options#css-preprocessormaxworkers)仅用于本机额外交叉检查，通过；最终原标准构建复验通过，2m22s，保留既有大 chunk 提示。

## 基线远端 CI

Draft #31 head `9fdd677d27fc9aff00e578eb11c64b956e8aa822` 的三条 CI 均成功，完整日志
确认实际合并测试该 head 到 `1da77a46180309d5c331320840b1b97d853e6a24`：

- [前端 42016419978](https://github.com/u7-u7/weknora-career/actions/runs/42016419978)：461 前端与 10 主题测试、完整类型检查、生产构建 1m8s。
- [后端 42016420158](https://github.com/u7-u7/weknora-career/actions/runs/42016420158)：1553 Go 顶层测试，0 失败/跳过，vet、14 备份环境和 9 私有解析 Python 测试通过。
- [原生 corpus 42016420037](https://github.com/u7-u7/weknora-career/actions/runs/42016420037)：6 包、91 顶层测试，0 失败/跳过，真实原生引擎参与。

这些是基线准确提交的结果，不覆盖本轮新增提交；新增提交 CI 须另查。

## 仍未完成

没有执行 OCR 或真实供应商、模型语义诊断/人工质量对照、并发/成本、全部页面/移动端。
本响应延迟不证明 native CPU 卡死后的子进程强杀和临时文件清理，也不代替全产品 Docker/
Redis 恢复矩阵。原十项任务范围继续保留，不因这些回归通过而标记全部完成。

![混合页明确需要 OCR](evidence/reader-mixed-needs-ocr.png)
![超时无输出](evidence/reader-timeout-no-output.png)
![旧尝试已有后续记录时禁用重试](evidence/reader-historical-retry-disabled.png)

![超限文件保存前拒绝](evidence/reader-oversize-rejected.png)
![不可解析文件的处理建议](evidence/reader-encrypted-rejected.png)
