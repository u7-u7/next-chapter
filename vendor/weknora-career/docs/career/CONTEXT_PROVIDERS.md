> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# ADR：Native 优先与可选 OpenViking

日期：2026-10-29。**历史审查状态：来源/API/设计已审查；当时 adapter、部署、删除证明和对照评估尚未实现/运行。** 当前增量见下方日期记录；不把此文档或 HTTP mock 当作可用集成。

2026-11-05 增量：已按官方 v0.5.3 实现独立 HTTP 数据层，真实引擎三身份写读/检索/删除
与实际进程重启验收通过；单独投影同意、durable outbox 和应用召回尚未接通，
详见 [OpenViking HTTP 数据层](OPENVIKING_HTTP.md)。当前仍未启用用户记忆投影；
下文 v0.5.2.1 表格保留为历史审查依据，不代表本次运行版本或完整能力已验收。

## 2026-10-30 本地源码复核更正（当前执行边界）

下文“直接复用MemoryService作为规范存储”保留为**历史设计意图**，不能当作已经安全
接通或当前允许的写入路径。MemoryService.Remember/CreateItem/UpdateItem写后会按
workspace配置调用storeItemEmbedding；普通Recall可能把active记忆注入其他会话。
原scope/repository只有tenant+subject，尚无Career purpose隔离、当前私有来源生命周期
和本模块CAS确认边界，直接写入会带来未经本次授权的模型/embedding副作用。

当前先做私有DB管理闭环设计（参见公开验证说明）：用户候选→显式确认→编辑回
pending→来源追溯/删除及DB行不存在验证；不写普通native memory_items/共享KB，不调用
embedding，不建立空壳provider。正常职业目标/反馈允许保存；确切凭据、非法控制字符、
超长输入严格拒绝而不静默删改。用户确认不是客观事实或技能掌握证明。

149/150只是私有来源policy/chunks与pending purge/受阻关键词检索，不是已验证的memory
索引；不得把未索引/从未外部发布称purged。完整native/OV上下文桥接、真实检索及删除
证明仍待后续独立实现和验收。本次仅更正文档，不声称完成这些功能。

## 历史决策（需满足上方安全门禁后再推进）

NativeWeKnoraContextProvider复用真实 `MemoryService`，作为默认功能和已确认记忆的规范存储；OpenViking是可独立部署、默认关闭的投影/检索增强。简历、JD、面试原文始终在native RAG，不复制到OV。职业技能证据是用户确认的能力记录，不自动变成可执行Agent Skill。

Native已存在Recall/SearchMemory、Create/Remember/Confirm/Reject/Update/Delete/Clear、分页与设置；每项300 rune，默认200条active；长任务经验/技能证据应存Career结构化实体并链接短记忆，而非硬塞长文。scope由已认证调用者派生，尤其不能误用共享Agent执行租户。Native空结果会降级，不足以证明provider健康。

来源：[MemoryService](https://github.com/Tencent/WeKnora/blob/40192ace214ca046a86b590d69c1fe7286f3423e/internal/types/interfaces/memory.go)、[scope](https://github.com/Tencent/WeKnora/blob/40192ace214ca046a86b590d69c1fe7286f3423e/internal/application/service/memory/scope.go)、[原生类型](https://github.com/Tencent/WeKnora/blob/40192ace214ca046a86b590d69c1fe7286f3423e/internal/types/memory.go)。

## 固定版本与许可证门禁

| 项目 | 已核验版本 | 限制 |
|---|---|---|
| OV server stable | v0.5.2.1 / `f5e6203033a13469c3d9a937f2ca39492ea69c51` | 2026-10-27发布；不使用moving latest；镜像digest未验证 |
| Python SDK | python-sdk@0.1.17 / `4ab22a4923452362b60aef2826c2083ce36168d2` | 独立tag；server要求>=0.1.17；集成需冻结兼容版本 |
| Go SDK | stable SHA内sdk/go，Go1.22 | 独立发行版本未验证 |
| TypeScript SDK | stable SHA内package 0.1.0，Node>=18 | npm发布未验证，license metadata冲突 |

当前server LICENSE与Go/Python/TS client源码头均为AGPL-3.0；TS package.json却写Apache-2.0，不能仅凭package metadata认定宽松许可。先不vendor或import SDK，倾向原创小型Go net/http client和独立未修改服务，**这只是技术边界，不是许可豁免的法律结论**。分发、修改、网络交互义务、对应源码、组合工作及SDK冲突需专业/维护者确认后再部署发行。

来源：[稳定release](https://github.com/volcengine/OpenViking/releases/tag/v0.5.2.1)、[LICENSE](https://github.com/volcengine/OpenViking/blob/f5e6203033a13469c3d9a937f2ca39492ea69c51/LICENSE)、[Go头](https://github.com/volcengine/OpenViking/blob/f5e6203033a13469c3d9a937f2ca39492ea69c51/sdk/go/client.go#L1-L2)、[TS头](https://github.com/volcengine/OpenViking/blob/f5e6203033a13469c3d9a937f2ca39492ea69c51/sdk/typescript/src/client.ts#L1-L2)、[TS metadata](https://github.com/volcengine/OpenViking/blob/f5e6203033a13469c3d9a937f2ca39492ea69c51/sdk/typescript/package.json#L1-L5)。

## Provider契约（设计）

- `Inspect/Capabilities` → disabled/unconfigured/ready/degraded/incompatible/unauthorized等真实状态。
- `UpsertConfirmed(record, operationID, expectedVersion)` → native ID/version/hash/projection receipt；未确认候选拒绝写入。
- `Search(query,kinds,limit,budget)` → requested/actual provider、degraded原因、结果ID/version/provenance；结果必须经native active/confirmed/scope/source验证。
- `Delete(recordID,deletionGeneration,operationID)` + `VerifyDeletion(receipt)` → 分阶段删除证明；没有证据不得返回purge complete。
- Canonical CRUD/export可由Career repository而非provider承接，但身份、版本、确认、删除一致性不能缺失。

原子写native + outbox；确定性URI用replace投影；编辑增加版本；收到OV候选先过滤已删/过期/未确认/旧版本再排序。OV故障明确degraded并使用真实Native；用户关闭记忆时双方均关闭，不能借fallback绕过同意。

## 已核验HTTP表面

基础路径`/api/v1`；通常是`status/result/error`响应，OVPack例外为ZIP。

| 操作 | 固定版真实接口 | 关键区别 |
|---|---|---|
| 写 | POST `/content/write` `{uri,content,mode:"replace",wait:true,tags:["app=weknora-career"]}` | 不是CAS；文件可能提交后索引刷新失败；需读取校验再幂等重试，不能append重试 |
| 读/列 | GET `/content/read?uri=...`、GET `/fs/stat`、GET `/fs/ls` | 默认不请求raw=true；分页完整性不可臆测 |
| 检索 | POST `/search/find` `{query,target_uri,context_type:"memory",level:2,limit}` | 需要真实embedding；显式Career子树和tags；不假定分数0–1 |
| 上下文 | POST `/search/search` mode=context | **不支持target_uri，400**；不适合不经筛选的Career私有检索；`/search/recall`已弃用 |
| 删 | DELETE `/fs?uri=...&recursive=false&wait=true` | 有效缺失路径幂等；count为估计，不是删除证明 |
| 导出 | POST `/pack/export` `{uri,include_vectors:false}` | ZIP manifest/path/size/SHA256；只导本人Career子树 |
| 索引 | POST `/content/reindex` + GET `/tasks/{id}` | 非事务；没有`/maintenance/reindex` |
| 健康 | `/health`、`/ready` | 存活/子系统ready不等于CRUD/检索/删除已验收 |

来源：[content](https://github.com/volcengine/OpenViking/blob/f5e6203033a13469c3d9a937f2ca39492ea69c51/docs/en/api/12-content.md)、[retrieval](https://github.com/volcengine/OpenViking/blob/f5e6203033a13469c3d9a937f2ca39492ea69c51/docs/en/api/06-retrieval.md)、[filesystem](https://github.com/volcengine/OpenViking/blob/f5e6203033a13469c3d9a937f2ca39492ea69c51/docs/en/api/03-filesystem.md)、[OVPack](https://github.com/volcengine/OpenViking/blob/f5e6203033a13469c3d9a937f2ca39492ea69c51/docs/en/api/14-ovpack.md)。

## 身份、安全和PII

OV account是tenant边界，user是account内私有边界；`viking://resources`默认account共享。Native tenant映射稳定opaque account ID，完整typed principal映射无碰撞opaque user ID；不使用email/display name。`viking://user/{uid}/memories/...`才是私有路径，peer不是安全边界。

API-key模式由用户key决定account/user，不能共享一个用户key再拼任意身份header。trusted模式需要matching root key +服务端注入的identity headers且只置于私有可信边界，不能接收浏览器自报scope。默认空target搜索会包含共享资料，必须显式限定并对返回URI/ID再检查。

v0.5.2.1 hotfix禁用了Session中**新**敏感值自动发现；应用必须自己最小化/脱敏/确认。不开session自动提取，不上传raw resume/JD/interview，不执行skill evidence。许可不等于数据跨境/供应商保留策略已获同意。

来源：[多租户](https://github.com/volcengine/OpenViking/blob/f5e6203033a13469c3d9a937f2ca39492ea69c51/docs/en/concepts/11-multi-tenant.md)、[身份模式](https://github.com/volcengine/OpenViking/blob/f5e6203033a13469c3d9a937f2ca39492ea69c51/docs/en/guides/04-authentication.md)、[hotfix](https://github.com/volcengine/OpenViking/releases/tag/v0.5.2.1)。

## 删除证明是独立门禁

先持久化native tombstone/generation并立即阻止recall/export，再删除provider/index/cache；保留request/task ID、URI、native version、ack、待处理状态与最后验证时间。区分逻辑删除、remote pending、在线存储验证、备份retention unknown；不能从HTTP200推出物理安全擦除。

验证须覆盖read/stat真正not-found（403/超时不算）、list/export/canary、scoped vector search、parent summary、app cache、旧outbox/晚到index、服务重启，以及用户A/B/租户C隔离。OV远程索引即使delete task completed仍可短暂返回陈旧数据；cache generation失效不等于物理键删除；备份/导出是独立保留面。

**Native源代码风险，尚未运行复现：** 单条`DeleteItem`显式删除embedding行；`DeleteAll`只删memory_items。已检查PG/SQLite schema无embedding FK cascade或相应hook。因此bulk Clear可能留embedding孤儿行；search join live items，所以不是已证明的召回泄漏。必须单独检查item与embedding残留行数，不能以搜索/导出为空证明完全purge。DeleteItem tombstone失败仅记录并继续，Career可靠删除需自己的durable fence/outbox。

来源：[Native删除实现](https://github.com/Tencent/WeKnora/blob/40192ace214ca046a86b590d69c1fe7286f3423e/internal/application/repository/memory.go#L296-L322)、[schema](https://github.com/Tencent/WeKnora/blob/40192ace214ca046a86b590d69c1fe7286f3423e/migrations/versioned/000084_memory.up.sql#L149-L163)、[OV delete](https://github.com/volcengine/OpenViking/blob/f5e6203033a13469c3d9a937f2ca39492ea69c51/openviking/service/deletion.py)、[cache](https://github.com/volcengine/OpenViking/blob/f5e6203033a13469c3d9a937f2ca39492ea69c51/docs/en/guides/14-ragfs-cache.md)。

## 部署和D5/D6验收

服务Python>=3.10、HTTP1933。官方OSS Helm默认1 replica、request500m/1Gi、limit2CPU/4Gi、PVC20Gi，只是配置默认，不是测得容量。可先用2vCPU/4Gi/20Gi作为小型合成文本POC假设，再测量。使用批准的外部模型不要求本地GPU；本地模型另算资源。固定embedding模型/维度；模型变更需重建索引。启用`--without-bot`，不开Gateway，不改WeKnora model base URL；持久卷、私网/TLS、secret管理与预算单独配置。

验收必须包括native-only候选/确认/编辑/删除/重启、双用户双租户、OV真实synthetic canary CRUD/search/export/delete、身份错误和429/5xx/模型不可用、写提交后断线、旧写复活防护、删后索引/缓存/备份界限、成本/延迟/内存/磁盘。当前均未运行；没有授权OV endpoint/key/model/budget，不做付费调用。

来源：[部署](https://github.com/volcengine/OpenViking/blob/f5e6203033a13469c3d9a937f2ca39492ea69c51/docs/en/guides/03-deployment.md)、[Helm默认](https://github.com/volcengine/OpenViking/blob/f5e6203033a13469c3d9a937f2ca39492ea69c51/deploy/helm/openviking/values.yaml)。
