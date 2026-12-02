# OpenViking 记忆投影应用接口

本增量将 [166 存储协议](MEMORY_PROJECTION_STORE.md) 与 [实际 HTTP 客户端](OPENVIKING_HTTP.md) 接入应用。默认关闭；Native Career、原生知识库与面试不依赖此服务。它提供确认短记忆的可选投影，不复制原始简历/JD，不自动召回到模型。

## 部署配置

在现有配置中显式设置，默认可全部省略：

```yaml
career_openviking:
  enabled: false
  address: https://your-private-openviking.example
  deployment_id: 15e70d46-01ef-437f-a3d3-24aa4c4286cd
```

示例 UUID 应换为该部署独有且持久的 UUID。密钥只由 `CAREER_OPENVIKING_KEY_FILE` 指向仓库外、仅 owner 可读写的普通文件；不接受 symlink、公开权限文件或 YAML/浏览器密钥。内容为 32–512 个可打印非空格 ASCII 字符，可带末尾换行。HTTP 明文仅限字面 loopback IP；HTTPS 验证证书。客户端不继承代理或重定向。

只有缺省未配置时完全不启动网络 worker。配置有效但 `enabled: false` 时，禁止新正文消费，仍运行已有发送的只读核对和 retired 清理；不要通过删除配置/密钥期待旧数据已经删除。个人全局发送关闭则由 DB 同时 retire 相关授权，清理继续且不退还可能发送额度。

接收方摘要由规范 endpoint + deployment UUID 构建，未使用 key 的公开哈希。轮换同一部署 key 不改授权的远端身份；换部署 UUID/endpoint 不会自动向新服务清理旧授权。需要保留原部署清理访问能力；本增量没有多历史 endpoint/key registry。错误配置失败时仅返回固定错误，不记录密钥或远端正文。

## 本人接口

全部位于 `/api/v1/career/memory-projections`，仅当前 active web user + 精确 membership 可访问，机器 key 不开放。未知 owner 字段/重复或无关 query/null 必填字段拒绝；返回 no-store。每条记录都由服务器从登录作用域重建 owner。

| 方法 | 路径 | 输入与行为 |
|---|---|---|
| GET | `/capabilities` | 无 query。返回 available/reason、可用时接收地址、max_use_hours=720 及独立查询可用标记 recall_available；ready 表示应用 worker 已配置并运行，不是供应商健康/质量证明 |
| POST | `/intents` | memory_id、expected_revision、purpose、use_until（RFC3339）。仅当前 confirmed、确认修订一致、来源未变化。返回服务器固定 id、准确 content、revision、purpose、destination、use_until、5 分钟 expires_at；预览不发远端 |
| POST | `/intents/:intent_id/confirm` | explicit_confirm=true、idempotency_key。202 返回独立授权代；同一号/同一键恢复原回执，不创建另一发送。部署暂停时拒绝新确认调用，可从历史只读核对已存在的代 |
| GET | `` | limit/offset，可选 memory_id。返回 `{items,total,limit,offset}`。包含来源已经删除的保留清理记录；不含正文 |
| GET | `/:projection_id` | 只读核对一代；重新验证 canonical 生命周期 |
| POST | `/:projection_id/revoke` | 严格空 JSON `{}`。幂等 retire，部署禁用发送时仍开放，不要求个人发送开关 |

用途为 interview_practice、learning_plan、career_coaching。公开 View 只有 id、memory_id、memory_revision、purpose、destination、use_until、created_at、retired_at、send_started、acknowledged、ready、cleanup_state、error_code。不导出 owner、recipient/body 哈希、request key、worker/send token 或供应商内容。

`ready` 是精确 Ref 观测加当前本地资格；它不授权未来模型发送。每次应用使用仍必须重新核验；后续 [独立查询 API](MEMORY_RECALL_HTTP.md) 要求逐次同意/重建正文，[面试消费端](INTERVIEW_RECALL_CONTEXT.md) 则另有显式选择与最终消息同意。`verified` 只表达精确 Ref 的三项缺失及存储协议的在途写栅栏，**不是父级摘要、其他缓存、备份/WAL 或物理擦除证明**。

## Worker 与删除

阻塞 Run 由现有 ResourceCleaner 启停；一次 Claim 最多处理一代，lease 30s，IO 总 deadline 最多 20s 且早于 lease 1s，正文调用还受 use_until 限制。每 250ms 复核已持久授权/来源/个人设置，失效则取消在途发送。Complete 在独立 5s 有界事务中补记确定事实，过期 lease 不能发布。

Write 失败可能已经落盘；永不自动重发正文，后续只 Observe。retired 则 Delete + Observe；403、超时及部分观测错误不能变成 absence。暂停发送仍可核对/清理。当前循环固定 1s、错误 2s，记录层调度保留 30s 核对和额度不足 1min 退避。

删除影响预览新增 `memory_projection` / `retire_projection`，列出当前代及 send risk，并把许可/发送状态绑定到级联同意。删除 canonical 后验证投影行保留且已 retire，不将其冒充 DB 已擦除；历史仍可读取清理进度。原记忆 external_publication 汇总投影可能发送，index_state 仍只说明原生记忆索引，不代替投影状态。

实际结果见 [应用接线验收](MEMORY_PROJECTION_RUNTIME_ACCEPTANCE_2026_11_06.md)；后续查询见 [独立召回](MEMORY_RECALL_HTTP.md)，候选到面试见 [消费闭环](INTERVIEW_RECALL_CONTEXT.md)。其他消费端、所有已生成摘要/缓存清理和 Native/OV 同条件人工质量评测仍待完成。

## 169原生策略前提

投影意向/确认/worker重核还必须满足当前memory的[原生策略](MEMORY_USAGE_POLICY.md)：purpose在允许列表且grant.use_until不越过native.use_until。用户请求越界直接拒绝，不静默延长/裁剪。旧无策略active grant在迁移时retire，清理责任保留；保存原生策略本身不授予外部投影/查询许可。
