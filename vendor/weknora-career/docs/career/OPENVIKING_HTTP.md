# Career OpenViking HTTP 数据层

状态：HTTP 客户端、166 独立授权/outbox 及默认关闭的应用 worker/API/页面已接线，并以真实 v0.5.3 验证投影/撤销/来源删除和浏览器恢复。167接通[独立查询召回](MEMORY_RECALL_HTTP.md)，168补上[显式候选到面试模型](INTERVIEW_RECALL_CONTEXT.md)的独立同意与消费时核验；其他消费端、完整摘要/缓存清理与人工质量评测仍未完成。详见 [应用接口](MEMORY_PROJECTION_HTTP.md) 和各阶段实际验收。

166 [独立同意与 outbox 存储](MEMORY_PROJECTION_STORE.md) 的历史切片先验证了真实 PG 状态协议；后续应用接线证据单独记录，不把客户端、存储测试和真实应用验收混称一项。

## 固定来源与运行边界

- 官方服务 v0.5.3；API 源码审查固定到 [178a8cdfb41b51e7d24c4bf79a13cc54981e0ee8](https://github.com/volcengine/OpenViking/tree/178a8cdfb41b51e7d24c4bf79a13cc54981e0ee8)。
- 本机验收选用 PyPI 官方 `openviking-0.5.3-cp310-abi3-macosx_14_0_arm64.whl`；PyPI 列出的 SHA-256 为 `42f6628a114385bf4c4e579ff93eab51cd3d12e041a1530c7f480d7761ee9c2d`。发行包版本和审查源码引用分别记录，不将版本号等同于可重建的二进制证明。
- 服务在仓库外独立 venv/私有工作目录运行，使用 localhost 与随机测试 root key；不把上游 Python/Go SDK 或服务源码加入 WeKnora 模块，不修改 WeKnora 的模型地址。
- 实际 v0.5.3 wheel 的 CLI 为显式 `--bot` 才启用 Bot，没有历史文档中的 `--without-bot` 选项；本次省略 `--bot` 启动，不能把过时启动命令写成已运行成功。
- 官方服务为 AGPL-3.0；独立 HTTP 边界不等于许可豁免。原许可证和来源继续适用于服务及其发行；本增量未新增服务打包/分发方案。
- 合成验收使用显式本机 embedding/VLM 接收端，不自动读取 Codex 登录、真实模型密钥或用户原件。向量引擎与存储操作是真实服务，合成向量和响应不能当语义质量分。

本次 macOS arm64 / Python 3.12.16 的 [315 项依赖版本清单](evidence/openviking-0.5.3-macos-arm64-installed.txt)
SHA-256 为 `c11ffab9a33bc8f215f320fbd1c081bc143e8ea7cc068730718a3f4ca9df05d5`。
它记录本机实际安装状态，不代表 Linux/Docker 或所有 Python 版本均已验收。

## 客户端行为

实现位于 `internal/infrastructure/careeropenviking`，使用标准 `net/http`：

- `New` 要求明确的 trusted-mode 地址与密钥；HTTPS 正常验证证书，明文仅接受字面 loopback IP。禁用代理继承与重定向，不自动重试，限制超时、响应头与响应正文。
- tenant 和完整 typed web principal 分别确定 opaque account/user；服务端注入 `X-OpenViking-Account/User/Role=user`，不接受调用方 URI、共享 `resources` 目录或浏览器 owner 字段。
- 每个文件固定在 `viking://user/<opaque-user>/memories/weknora-career/<memory-id>/<revision>-<generation>.md`。新 generation 使用新路径；这防止旧写覆盖新文件，但**不能代替旧文件的 durable 删除与候选过滤**。
- `Write` 校验当前输入为有效 confirmed snapshot，只发送其短记忆正文，不发送来源原文或来源链。请求使用 `replace`、`wait=true` 和 `app=weknora-career` tag；检查内容更新、向量维护状态并逐字读回。已经提交文件后仍可能失败，调用方必须按结果未知处理。
- `Find` 明确限制 Career 子树、memory、L2、tag、数量，关闭正文读取。只返回 URI 解出的 immutable Ref 和实际 score，不转发外部摘要；分数不假定为 0–1。异域、非规范、重复或错误类型候选使本次结果失败。
- `Read/Stat/Delete` 只能由 canonical Ref 构造个人路径；401/403 不当作删除成功，只有明确 NOT_FOUND 才表示该读/查目标当前不存在。Delete acknowledgement 不证明父级摘要、其他缓存、备份或晚到写已删除。
- 所有错误只返回固定错误或本地 context 错误，不转发供应商响应正文、路径或认证信息。
- `Observe` 用预期正文 SHA-256 核对当前原文、stat 与精确 immutable 文件 URI 的 query-less find，分别返回正文 matching/different/absent、metadata present/absent 和 retrieval visible/absent；依赖错误保留 unknown 和独立 error。它不发送正文、不重新 embedding、不创建授权或删除证明。检索不可见不等于底层向量行、摘要或备份均已清除，三个连续读取也不是原子快照。

客户层不授予访问权限、不核验活动 membership、不创建投影同意，也不直接进入最终模型上下文。将其接入运行链路前，必须由 repository/worker 从当前认证身份重建记忆与来源、绑定独立同意、用途、期限、接收方配置和具体字节，处理发布前后版本检查、撤销与晚到写清理。现有 interview-memory 同意不隐式授权 OpenViking。

## 验证入口

常规包测试与 `-race` 覆盖请求边界、候选校验、读回不一致、索引未完成、错误/超限/重定向/取消、不重试和未确认内容拒绝。包已加入 `scripts/verify_career.sh` 的 domain 包列表。

真实服务专用测试使用 build tag，不混入普通 CI 或自动继承供应商变量：

```sh
# 只对隔离的官方服务运行；测试 key 从私有配置注入，勿写入命令历史或日志。
go test -p 1 -tags career_openviking -count=1 -v \
  ./internal/infrastructure/careeropenviking \
  -run '^TestOpenVikingNativeMemoryRoundTrip$'
```

必须显式提供 `CAREER_OPENVIKING_TEST_URL` 和 `CAREER_OPENVIKING_TEST_KEY`；带 tag 缺配置会失败，不能用 skip 变绿。测试创建三个合成个人空间（同租户两用户、同用户另一租户），执行真实写/读回/stat/向量查找、跨身份直接 URI 访问、删除后的 read/stat/find 与父级摘要检查，并检查另外两个空间不受删除影响。所有写前注册清理；没有运行结果时，不宣称此项通过。

## 2026-11-05 实际结果

- 常规 `go test -race -p 1 ./internal/infrastructure/careeropenviking ./internal/careermemory` 通过；带 `career_openviking` tag 的客户端 `go vet` 通过。
- 官方 v0.5.3 trusted 服务与真实本地 RAGFS/vector 引擎：三身份写/逐字读回/stat/find、跨身份直接 URI 拒绝、删除后 read/stat 明确 NOT_FOUND、find 不再返回、另两身份数据保持可读，首轮测试通过（1.66s）。
- 重启分阶段测试：先保存一条存活 canary 并删除另一条；核对目标进程后 SIGTERM，确认原 PID 40198 结束，再启动 PID 41143。新进程仍为 0.5.3。verify 阶段通过（0.56s）：存活内容与向量可用，已删除原文/元数据/检索候选没有复活。不能用新建 HTTP client 代替此进程重启证据。
- 上述两阶段与首轮共观察 34 次本机合成 embedding、0 次聊天；未使用真实供应商和泄露密钥，没有真实质量分。
- 换用仓库中的合成接收端后，在同一真实服务上复验 `-race`。最终还覆盖错误 root key 被拒绝，六个顶层测试（客户端五项、真实服务一项）通过；两次接收端复验累计 14 次 embedding、0 次聊天。计数独立于前一接收端的 34 次，不混作质量指标。
- 测试还对 Career 子树顶层 abstract/overview 做了删除后读取检查。此路径没有生成 VLM 摘要（聊天计数 0），**不声称验证了已生成摘要内容的完整清理**；所有层级摘要、完整分页、索引底层残留、缓存、晚到写与备份仍需独立证明。

可复用的合成模型接收端为 `scripts/testdata/career_openviking_provider.py`，启动命令：

```sh
python3 scripts/testdata/career_openviking_provider.py --port 18106
```

仅在独立服务配置中设置 `embedding.dense`：provider=`openai`、model=`synthetic-career-16`、dimension=16、input=`text`、encoding_format=`float`、api_base=`http://127.0.0.1:18106/v1`、api_key=`synthetic-local-only`；VLM 同样指向该 localhost、model=`synthetic-career-chat`、max_retries=0。显式设置私有 storage.workspace、agfs/vectordb=`local`、trusted auth 与新随机 root key，关闭 intent/rerank；本次不启用 Bot。不要把测试配置覆盖到真实服务。

重启测试用同一私有 `CAREER_OPENVIKING_TEST_RESTART_STATE` 文件，分别设置 `CAREER_OPENVIKING_TEST_RESTART_PHASE=write` / `verify`，运行 `TestOpenVikingNativeRestartRetention`；两阶段之间应由操作者核对并重启其专用服务进程。write 阶段保留一条合成 canary 供重启，verify 阶段注册清理；中途失败应按该私有状态核对并清理，不能假定没有远端写入。

此客户端阶段当时尚缺应用 outbox/同意/UI。后续已有 [实际应用接线](MEMORY_PROJECTION_HTTP.md)、[独立查询披露](MEMORY_RECALL_HTTP.md)与[面试消费端](INTERVIEW_RECALL_CONTEXT.md)。其他消费端、完整生成摘要/缓存清理及 Native/OV 同条件人工质量评测仍未完成，不声明完整记忆增强交付。

## 响应未知与晚到写入的真实服务补验

后续增量以同一隔离 v0.5.3 服务和仓库合成接收端执行，没有应用 DB 结构变更、真实模型或真实资料：

- 响应丢失：仅在官方服务真实 `content_updated=true` / `vector_status=complete` 后关闭转发连接，客户端收到 unavailable；记录恰好一次写转发。随后 `Observe` 返回 matching/present/visible，未重发正文；实际删除后返回三项 absent。
- 两次 Observe 前后分别读取本机模型计数，embedding 数都保持不变。这里使用精确 URI 的 filter-only find，不以包含其他候选的语义 top-k 空结果替代删除核对。
- 晚到写入：将旧 generation 的真实写请求阻挡在转发前，先执行旧 Ref 的删除并成功保存新 revision/generation，再释放旧请求。实际观察旧文件会重现，而新文件仍保持自己的内容与索引。这是**远端能力限制的负面证据**，不是防复活功能已完成。
- 等旧写结束后再次删除旧 Ref，核对旧正文/元数据/检索记录均 absent，另一个 generation 的内容保留。后续 worker 必须持久记录待清理 generation、立即拒绝旧候选，并在在途写结束/重启恢复后再次核对与删除，不能收到一次 DELETE 成功就将 outbox 标记彻底完成。

本地常规状态测试还覆盖不同正文、403 与索引 503；错误保留未知，不转成 absence。
真实服务用例为 `TestOpenVikingNativeLostWriteAcknowledgement` 与
`TestOpenVikingNativeLateWriteNeedsLifecycleFence`。前者还需显式提供仅本机的
`CAREER_OPENVIKING_TEST_COUNTERS_URL=http://127.0.0.1:18106/counts`，缺配置在写入前失败。

## 远端 CI 记录

Draft #29 的准确 head `891b60bbf826230da26bb68b7edd38a795b57bd3`，
[backend run 42000359908](https://github.com/u7-u7/weknora-career/actions/runs/42000359908)
已成功。完整日志确认合并测试此 head 到 `94aeedd84d1e7f26af2f93a2bae8a928c1b6c875`，
34 个 Go 包、1546 个顶层测试通过，0 失败/跳过，同范围 vet、14 个备份/恢复 Python
测试与 9 个私有解析 Python 测试通过。该 CI 运行普通客户端测试，不启用
`career_openviking` tag；真实 OV 结果来自上方本机独立服务，不能混称远端 CI 已运行 OV。
此记录不覆盖后续 Observe/故障增量的 head，后续提交须另查其准确 CI。

169又增加[原生用途/期限](MEMORY_USAGE_POLICY.md)作为投影和模型使用的共同前提。原生手选模型可以在完全未配置OpenViking时运行；独立grant不能超出native policy。实际应用/浏览器及无OV配置证据见[原生策略验收](MEMORY_USAGE_POLICY_ACCEPTANCE_2026_11_06.md)，仍不表示真实质量或所有派生摘要完全清除。
