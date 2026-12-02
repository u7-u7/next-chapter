# 整份模型诊断：真实 JWT、Redis 与浏览器受控验收

日期：2026-11-14。实现契约见 [API v0.12](API_CONTRACT_V0_12.md)。本页不是真实模型质量、完整浏览器或整个 Career 已完成的声明。

## 代码与真实集成修正

完整实现包括原文/可选人工审阅双 coverage、分段与完整汇总、逐 call 披露/同意/预算、持久状态与决定历史、队列/API/现有页面。既有规则检查保持独立。

- `7bb76c412` 修复 Claim 遇到排队意向过期时，调用已 expired 而报告仍 queued 的问题。新增真实 PG 用例先失败、修正后通过；无 lease/发送/预算，随后 Pending/Get/Claim 稳定。没有将五分钟等待缩短为生产行为或删除发送事实。
- Root 在仅启用 diagnosis 的实例中实际复现另一缺口：诊断 capabilities 有允许模型，但偏好目录为空，正规个人密钥 PUT 返回 503。
- `21da77d8b` 把独立诊断 allowlist 接入原共享个人密钥/偏好目录。旧生成开关没有打开；只诊断启用的 production DI、真实加密 repo、关闭后撤销和旧构造兼容检查通过。
- Root 重新构建该准确代码并正常重启验收 API，保持同一合成账号 JWT；同一正规密钥路由返回 200，偏好目录可选该模型，诊断 ready。此时本地模型 fixture 请求仍为 0。未借用共享部署密钥替代个人 key。

## 本轮真实运行环境

在现有本地 PostgreSQL 的独立临时验收数据库从空 template0 正式迁移，实际为 173/dirty=false；不是新应用数据库依赖，没有迁移或覆盖原源库及此前 172 恢复数据库。

使用全新签名/AES 身份、保留域名的合成账号、正常注册和登录取得真实 JWT。Redis 为专属验收实例的独立 DB14，与 172 只读初验的 DB13 分离；队列是实际 Redis/Asynq，不是内存 TaskEnqueuer。私有 reader 是新令牌的真实 Linux HTTP 服务，保留原非 root/read-only/tmpfs/cap/资源限制；loopback host 网络属于可信开发模式，不冒充生产容器网络验收。

仅 diagnosis 的部署开关打开，模型 allowlist 仅有新建的 SYNTHETIC loopback 模型；个人凭据只填合成 token，所有其他供应商/生成及 OpenViking 配置关闭。原真实密钥没有使用。模型响应来自显式本机 OpenAI-wire fixture，UI/结果均有 SYNTHETIC 标记，不是缺服务时偷偷返回的产品 fallback。

## 已实际通过的单片原文链

| 检查 | 实际结果 |
|---|---|
| 注册/登录 | 正规注册和登录成功，真实 JWT；不是前端注入或 typed-context 身份 |
| 来源 | 实际 multipart DOCX 上传 201；正式 extraction 请求 202，经真实 Redis 和 Linux private HTTP parser 成功，原文/输出保存于 PostgreSQL |
| 规划/披露 | 原文完整单片计划，取得实际 system/user messages；内容包含本次 SYNTHETIC 来源，披露中不含个人 API key；确认前 fixture 请求 0 |
| 明确确认 | 对这份完整消息发送 `approved=true` 和稳定幂等键，仅确认当前 call；真实 worker 完成一次原生 HTTP 序列化发送 |
| 结果 | report=complete、1 个原文 finding；这份原文全部 core 已完成。人工审阅未被选中，不宣称本例已经覆盖 review channel |
| 防重放 | 使用同一确认键重读/确认后，fixture 仍仅 1 次请求 |
| 个人决定 | 正规 review PUT 保存 accepted 决定，revision=1；不再调用模型，不修改来源事实 |
| 私有日志 | 配置的 DB/Redis 密码、签名/AES 密钥及两个合成模型密钥均未出现在私有 API 日志 |

上述是实际 JWT + PostgreSQL + Redis + Linux parser + native HTTP adapter 的单片链。没有将它与原先 typed-context/controlled TaskEnqueuer 的 PG 用例混称为同一证据，也没有把 fixture 请求次数当供应商真实费用。

## 正常登录浏览器：独立人工审阅与汇总

同一准确实现 `21da77d8b` 的 API、既有生产前端构建、真实 PostgreSQL/Redis 和 Linux reader 参与。在新浏览器页面正常填写合成账号邮箱/密码登录，没有注入 localStorage 身份，也没有拦截 API 返回。

1. 选择此前实际上传并解析的 DOCX 和版本，读取 70 字符原文。生成候选集，显式打开后，将一项改成明显标记的 SYNTHETIC 手工陈述，人工确认并保存不可变修订 r2。原件与原始提取文字保持原样；页面将改写标成“手工陈述”，引用仅作上下文。
2. 勾选单独包含已保存 r2，创建完整计划。原文 70 字符与规范人工审阅 JSON 1572 字符分别有独立完整范围，最多三次请求。创建计划、读取披露没有增加 fixture 请求。
3. 页面依次展开并检查原文、人工审阅、汇总的实际完整 system/user messages 和 loopback 目的地，每步单独勾选同意并确认。每步恰新增一次受控 HTTP 请求，没有自动发送其余步骤。完成前页面始终说明未授权部分不算完成；第三步后才显示两路覆盖完整及汇总完成。
4. 三个持久步骤和全部三条合成建议可读。人工审阅引用明确显示“非原件”、r2 和独立字符区间；实际高亮等于规范 review JSON 的 `[0,24)`，不伪造 PDF/Word 坐标。该夹具引用碰巧指向 JSON 开头，仅验证协议与定位，不代表建议有用或语义支持成立。
5. 分别保存接受、忽略、待确认决定。浏览器 reload 后重新选择来源并打开报告历史，三种决定、完整范围和摘要均保留，fixture 请求仍为四次（此前 API 单片一次，本例三次）。
6. 实际检查桌面 1470px 与手机 390×844 视口，文档宽度分别为 1470/390，没有横向溢出。手机 Tab 可进入引用文字区域并显示焦点；这不是完整无障碍审计。

截图为合成验收数据，已人工查看：[桌面人工审阅定位](evidence/2026-11-14/diagnosis-review-desktop.png)、[手机人工审阅定位](evidence/2026-11-14/diagnosis-review-mobile.png)。本例没有在浏览器重新上传文件，上传/解析采用本页前述实际 API 来源；不把它描述成上传也全由本轮浏览器完成。

随后正常停止并重启该验收 API（PID 56573 → 63043），保持同一签名配置与原 JWT、不重新登录。通过正规 API 重新读取报告、全部建议和个人决定，三个完整 JSON 与重启前完全相等；fixture 请求仍为四次。此证据只覆盖已完成报告的 API 重启重读，没有重启 Redis，也不覆盖在途崩溃恢复。

## 真实队列与原生 HTTP 的三条受控异常路径

在相同真实 JWT/Redis/worker 中分别创建新报告、披露并确认一次。本机 fixture 可控地执行以下行为，不调用真实供应商：

| 受控行为 | 实际持久结果 |
|---|---|
| 收到完整请求后关闭连接，不返回响应 | call=`unknown`、safe code=`delivery_unknown`，report=`partial`、unknown_calls=1、coverage_complete=false；无建议 |
| 返回合法 JSON 但明确 complete=false | call=`failed`、safe code=`incomplete_output`，report=`partial`、unknown_calls=0、coverage_complete=false；无建议 |
| 收到请求后暂停响应；普通取消 API 成功，再释放响应 | call/report=`cancelled`、coverage_complete=false；无建议，后续重读仍不发布 |

三条均保留 delivery_may_have_occurred=true；重放各自同一确认键未增加请求。每条只新增一次实际 fixture 请求；总请求及个人 reservation 都为七次，剩余十三次，没有将 unknown/取消回退成免费重发。fixture 最后恢复 success/held=0。该证据不是供应商收费证明，也没有覆盖运行中 API 崩溃、Redis 重启、凭据/权限/来源撤销等完整矩阵。

## 在途崩溃、队列归档缺陷与凭据停用

### 服务已收件时 API/worker SIGKILL

准确实现 `21da77d8b`，fixture 暂停已收到的响应，正规 API 显示 call=sending 后，对唯一验收 API/worker PID 63043 发送 SIGKILL，再以相同二进制、签名和数据库配置启动 PID 67432。不修改数据库时间、lease、队列或 reservation；原 JWT 持续使用。

释放原 HTTP 响应后，按真实 30 秒 lease 与 15 秒 sweep 恢复为 call=unknown/delivery_unknown、report=partial、unknown_calls=1、coverage_complete=false，无建议发布。只新增一次请求，累计 reservation=8；同一确认重放没有重发。Redis 没有在本例重启。

### 实际复现并修复未领取任务的归档阻塞

`21da77d8b` 使用固定 Asynq TaskID、MaxRetry(0)；两个本地执行槽满时第三次 dispatch 在 Claim 前报错，Asynq 0.26.0 将其归档并保留 hash。真实 Redis 实测前两份报告完成后，第三份仍为数据库 queued、队列 archived；释放容量并等待超过一次 15 秒 reconciliation tick，仍无第三次发送。没有删除旧归档来掩盖缺陷。

`84661ca4d` 移除固定队列 ID，让每次派发使用 Asynq 自带的新不透明 UUID；数据库原有 owner 锁、Claim/lease、send-consumed 和预算门禁仍控制发送一次。自动回归在现有测试文件中用 miniredis + 实际 Asynq 演练“暂时 Claim 错误 → 归档 → 同 call 再派发”：旧实现先失败，修正后通过。这个自动回归不冒充真实 Redis 或 PostgreSQL。

以准确修正构建 API 并正常重启为 PID 69184 后，**原来那份 queued 报告、原 call、原有效同意、原 JWT** 直接恢复 complete，只新增一次请求/预算；旧 archived task 保留。再运行全新三报告并发，实际同时 hold 两个请求，第三份 queued；释放后全部完成，恰好三次请求与三次 reservation。重放全部三个原确认，待实际队列 pending/active 清空后，计数仍不增加。累计请求/reservation=14。

局部 `^TestCareerDiagnosis` 普通与 `-race` 通过，同包 vet 和完整 server 构建通过。真实 PostgreSQL 的单次发送/历史隔离、unknown 不重新排队/迁移、最后一份预算并发三个指定顶层用例在修正提交再次通过，所有层级零失败/跳过。只读复核确认私有任务检查按 Type 屏蔽，不依赖旧 ID 前缀。高负载队列容量仍待验收：排队期间每次 sweep 可能新增调度副本，不能将本次三任务正确性称为无限规模保证。

### 发送后停用本人的合成凭据

准确修正 API 中再创建独立原文报告；fixture 已收件且 call=sending 时，经正规个人凭据 CAS PUT 从 personal 改为 blocked，再释放响应。结果为 partial、call=unknown/configuration_changed、coverage_complete=false，无建议发布；保留一次可能已发送及 reservation，累计请求/reservation=15。最后经正规 CAS 恢复该合成凭据为 personal r3，不使用部署共享 key，也不触碰真实账号密钥。停止本地发布不等于撤回提供方已收到的数据。

## 长 Unicode 原文、多层汇总与预算边界

准确修正 API 中实际上传另一份明确标记 SYNTHETIC 的 DOCX，经真实 Redis/Linux reader 提取后为 39079 UTF-8 字节、30827 个 Unicode 字符，包含中文和 🧪，三个原文 core 连续且不重叠：`[0,12928)`、`[12928,25847)`、`[25847,30827)`。在真实 JWT/队列/原生 HTTP 中分别披露并确认三个 leaf 和两个逐层汇总节点；每次只有当前一个请求被发送，最后才 complete/coverage_complete=true。

直接检查五次持久输入：各 leaf text 等于原文对应 rune 范围，按顺序拼接与整个提取文本及 SHA-256 完全一致；两个汇总均包含当次全部两个 child，最终树恰好遍历所有五个节点一次。全部五条建议通过 limit=2 的三次分页读回，没有用最终短摘要替代原始建议。五个确认重放不增加请求/预算。本例只原文多片；此前独立的原文+完整人工审阅+汇总三步浏览器场景仍是另一份证据，不混成同一输入。

浏览器沿用此前正常登录的会话，从保存的来源和报告历史打开五步骤结果。实际定位第二片 `[12928,12952)`，高亮精确等于含中文/emoji 的 rune 切片；整个定位文字与 30827 字符提取结果完全一致，标记滚动到可见区。桌面 1470px 和手机 390×844 均无横向溢出。截图均已查看：[长文桌面定位](evidence/2026-11-14/diagnosis-long-desktop.png)、[长文手机定位](evidence/2026-11-14/diagnosis-long-mobile.png)。这里是浏览器重读/定位，五次披露确认在正规 API 上执行，不冒称这五次均由浏览器点击完成。

本例恰新增五次请求/reservation，累计为 20/20；没有提高合成账号原有额度。随后对先前另一份尚未发送的计划，通过正规 API 披露并确认一个步骤，真实 worker 在发送前以 failed/capacity_limit 拒绝：delivery_may_have_occurred=false，无输出，无第 21 次请求或 reservation，report=partial/coverage_complete=false。预算计数仍不是供应商金额。

第一份长文本夹具实际只有 31279 字节、两片，验收脚本预期三片而失败，未发送任何模型请求。保留原记录，使用上述独立较长样本复验，没有篡改不可变原文或把两片结果包装成多层汇总。

## 正规 JWT 隔离与来源删除

在该独立合成验收数据库正常注册第二个保留域名账号并登录。通过正式成员 API 赋予合成空间成员角色，分别检查：其他用户在其个人空间、同空间 viewer、同空间 admin、同一来源用户切到另一个已加入空间的 admin 身份。每个上下文针对报告、建议、决定读取/写入、取消、call 意向、意向读取/确认和来源报告历史九类操作，合计 36 次请求，均为同一 404 响应并带 no-store。源用户在原空间的完整报告仍正常可读，没有额外模型请求。这不等于未参与的全部身份/并发撤权矩阵通过。

随后仅删除最早那份独立 SYNTHETIC 短来源，保留上述长报告供继续验收。正规删除预览明确包含 13 个诊断报告和可能发送提示；变更一项个人决定使旧预览 apply 返回 409，来源仍在。重新预览并明确级联同意后，正式 apply 返回 db_absence_verified/not_recalled。直接 SQL 按提前冻结的报告/call ID 检查：13 个报告、15 个调用、15 个意向和 3 份决定快照归零；13 条最小防重放 receipt 保留、report 链接归零，15 条已发送 reservation 原数保留。全部旧报告/建议/决定及已消费意向/确认路径 404，同 apply key 安全重读，无新请求或退款。此证据只证明声明的验收数据库对象不存在，不证明 WAL、备份、私有验收记录或远端副本擦除。

## 专属验收 Redis 空闲重启

确认独立 smoke Redis 容器的专属 recovery 标签、运行状态和 AOF=on，默认队列 pending/active 均为零后，正常 docker restart。它只服务本轮 173 DB14 与先前 172 恢复 smoke DB13，不是原源 Redis 或其他项目实例。真实 Redis run_id 改变，两条旧归档任务仍在，未清空或重建 Redis。

保持同一 JWT 与 API 进程，长报告/全部建议/决定的三个完整 JSON 与重启前完全一致；已删除短来源仍404，个人预算仍20，请求仍20。随后通过正规 API 创建新的不发送计划、披露并确认一步，实际 Redis/worker 消费新消息后以 capacity_limit 在发送前拒绝，delivery_may_have_occurred=false，剩余计划明确取消，没有额外请求或 reservation。此证据包括连接恢复和重启后新任务消费；没有活动任务跨重启，不证明在途队列恢复、旧 Redis 归档导入或完整应用备份恢复。

## v3独立集群恢复增量

实际173/v3快照已导入另一个有独立标签、卷和网络的目标集群，预检、默认ROLLBACK、COMMIT和check-result通过，186表/15序列核对。恢复host API使用原JWT/AES，七份完整JSON、原DOCX哈希、五条建议及r1/r2历史与源窗口一致；删除的13报告/旧意向仍404，13回执及20预算保留。原五确认重放不发送，27次恢复后跨scope拒绝，正常登录浏览器历史和长文精确定位通过。该快照corpora=0，Redis为新空DB15，仍不是非空索引、完整173 Docker或原队列恢复。源API恢复运行后的存储维护时间/两个序列变化也如实记录，未倒改数据。详见 [独立恢复证据](RESTORED_173_V3_ACCEPTANCE_2026_11_14.md)。

## 173完整容器浏览器增量

准确b987三镜像已从不可变归档构建，173五服务默认诊断disabled、初始模型0；受控私有YAML仅允许一个明确SYNTHETIC模型，精确127回环白名单保留SSRF检查，fixture共享app网络命名空间。正常浏览器登录后实际上传DOCX、解析、保存人工修正r2、选择完整审阅、分别披露并确认原文/审阅/汇总，恰3请求/3预算，保存稀疏决定并reload后保留。原文与“非原件”审阅引用分别核对，手机390×844无横向溢出。关闭发送许可后正常重启app/reader/fixture/frontend，原JWT四份完整JSON相等；fixture新epoch0与数据库预算3分别记录。详见 [173容器证据](FULL173_CONTAINER_ACCEPTANCE_2026_11_14.md)。这是受控短输入链，不是完整故障矩阵或真实质量。

另在同一b987容器完成文字PDF的真实浏览器上传→解析→手工修订r2→原文/审阅/汇总三次独立披露与确认→PDF页码引用→保存决定→reload后显式重开历史，原文69/69、审阅963/963，恰3请求。损坏/加密/纯扫描/混合扫描四例实际reader拒绝并在浏览器不展示部分/旧输出。页面任务说明缺少实时播报的窄修复`d3fe462b6`经46项现有测试、完整类型检查/构建和独立正式预览动态失败状态核对；没有归算为旧Docker镜像已包含修复或VoiceOver完成。见[PDF及状态证据](FULL173_CONTAINER_ACCEPTANCE_2026_11_14.md)。当前累计预算10，许可关闭，真实供应商0。

## 仍需继续

- 173 页面实际登录、单原文 + 完整已保存 review channel + 汇总、披露/确认、定位、个人决定、刷新与历史，以及上述长原文三片/两层汇总的正规 API 和浏览器重读已通过。更长/多片人工审阅、最大输入、复杂真实简历及真实语义支持性仍待验收。
- 已完成报告的 API 正常重启重读、在途 API/worker SIGKILL、三条异常路径、三任务真实 Redis 补派、发送后个人凭据停用、预算边界、四种身份隔离、声明范围的来源删除及空闲 Redis 重启/新任务消费已通过。另在准确b987完整容器实测个人发送许可/来源在途撤销、Redis在途正常重启及新任务消费、随后app/reader重启的13份完整JSON相等和删除路径仍404，见[173容器证据](FULL173_CONTAINER_ACCEPTANCE_2026_11_14.md)。成员在途撤销、队列崩溃/备份导入、数据库/备份恢复后删除不复活及数据保留的完整实际运行矩阵继续完成。
- 173 已有干净容器的上述受控浏览器链；完整非空业务历史/文件卷/原队列恢复、在途故障与旧模块回归继续验收，不能扩大为全部容器/业务矩阵完成。
- 旧 DeepSeek/百炼密钥未撤销，真实供应商调用继续关闭；轮换、安全设置和费用上限之后，才验证真实短/长简历输出、人工支持性和成本。

不据此勾选完整目标第 2 项或最终十模块验收。
