# 173完整容器：默认关闭与浏览器受控诊断初验

日期：2026-11-14。准确镜像源码为 `b987a366d0712c2e2daff5d7d4cf5c7dd93f17b0`。本页验证全新五服务中的一份合成DOCX、完整人工审阅及汇总诊断链，不是全部Career、真实供应商或语义质量验收完成的声明。

## 不可变构建与默认关闭

三个镜像均从该准确提交的不可变Git归档构建，默认AnyDoc和BrowserSkill保留，没有用关闭原生功能换取构建通过。

| 镜像 | 实际镜像ID | 构建终态 |
|---|---|---|
| app | `sha256:1b2b4fb6c8f02e61e3a160405c705c33265f2b76c3eed806505d276fc339750f` | 08:41:03 UTC，退出0 |
| UI | `sha256:9c8d41edfd80dcb6a76b171734df25954c1f43c907dcf62294a8b5be97125d0d` | 08:46:33 UTC，退出0 |
| private-reader | `sha256:a133066a39de39b351746aa1010a72096681580ee3ef8e7be2850e99cbddee82` | 08:46:40 UTC，退出0 |

全新postgres、redis、app、private-reader、frontend五服务就绪。直接SQL确认173/dirty=false、五张诊断表存在、初始models=0；不把普通health响应当迁移成功证明。认证system/info返回完整b987提交、Go1.26.11、db_version=173、db_migration_failed=false。

通过真实nginx正规注册和登录，默认diagnosis-capabilities为available=false、reason=disabled、models=[]，没有预置允许模型或启动发送。真实供应商调用为0。

## 仅启用明确合成目标

第一次在原生模型接口创建loopback目标被SSRF校验以400拒绝，没有把失败当创建成功。验收随后只对白名单中的精确127.0.0.1回环目标放行，没有开放任意内网地址或关闭SSRF检查。

使用独立私有完整YAML，仅允许一个新建的合成native模型UUID进入career_diagnosis_generation；其他生成/供应商配置保持关闭。fixture明确运行在app网络命名空间内，接收方是该命名空间的loopback，而不是误把Mac宿主机localhost当成容器localhost。该fixture只实现明确标记SYNTHETIC的受控协议，不是产品在服务不可用时的隐藏fallback。

个人假密钥经正规加密凭据接口保存，偏好目录能够选择同一允许模型；个人额度为10。部署允许、个人许可、预算与每个call的明确同意仍是独立门禁。准备完成时fixture请求0、held=0，保存配置或密钥本身没有调用模型；私有配置和密钥没有打入镜像。

## 真实浏览器完整链

浏览器正常登录后实际完成以下操作，没有注入身份、替换API或直接写数据库伪造提取结果：

1. 上传明确标记SYNTHETIC的DOCX，经实际Redis/private-reader解析；保存70个Unicode字符的原文。
2. 打开候选，人工修改并确认一项，保存不可变审阅修订r2。原件与提取文字不被改写；模型诊断选择当前已保存审阅，未发送未保存草稿。
3. 创建完整计划。原文独立core为 `[0,70)`，规范人工审阅JSON独立core为 `[0,1566)`（1812 UTF-8字节），最多三个请求；两种来源不混作同一事实证据。
4. 分别展开原文、人工审阅、汇总的完整披露，逐次勾选同意并确认。fixture计数按0→1→2→3推进，个人预算累计3；前一个确认没有自动发送其余步骤。
5. 两个leaf和一个aggregate summary全部succeeded后，报告才为complete、coverage_complete=true；原文完成70/70、人工审阅1566/1566、unknown_calls=0。汇总明确绑定两个已完成child，全部三条合成建议保留。
6. 对建议提交稀疏决定：接受一条、忽略一条，未列项保持待确认。实际持久决定revision=1只显式保存两项；不能把页面默认pending描述成额外显式确认。
7. 页面reload后重新打开同一来源和报告，三个步骤、三条建议及accepted/dismissed/pending显示保留，没有因刷新重发。

验收脚本曾错误要求稀疏持久快照显式列出pending项；首次断言失败记录保留。随后按实际接口的“仅存所列决定，其余默认待确认”语义核对API与页面，没有补写决定或修改产品来迎合断言。

这些建议和摘要均带SYNTHETIC及未验证语义质量说明。complete只证明本次选定提取文字与审阅范围的协议覆盖完成，不证明原件视觉内容/OCR完整、事实真实或建议有用。

## 人工审阅与原文定位

人工审阅引用明确标为“报告绑定的人工审阅文字（非原件）”，核对 `[0,24)` 高亮与报告绑定的规范review JSON完全一致；完整review text也逐字相等。桌面实际宽1200，scrollWidth=1200。该夹具引用指向JSON开头，只是位置协议验证，不冒充有用的语义证据或Word页码。

原文引用另行显示“绑定的原件提取文字”，`[0,24)` 高亮为原文相同切片，完整70字符提取文字保持一致。手机实际390×844、scrollWidth=390；键盘焦点进入原文区域，显示3px轮廓。没有横向溢出，也不以这条路径代替完整无障碍审计。

页面证据（仅合成材料）：[人工审阅桌面定位](evidence/2026-11-14/full173-manual-desktop.png)、[原文手机定位](evidence/2026-11-14/full173-original-mobile.png)。

## 容器正常重启与计数区分

09:13:55 UTC的实际复验完成app、reader、fixture、frontend正常重启。原JWT读取四份完整JSON与重启前完全相等，reader认证/网络命名空间就绪，fixture也处于新的app命名空间。

fixture进程重启导致计数开启新epoch：旧epoch已接收3次，新epoch重启后为0；数据库reservation仍3。不能把新进程计数0解释成此前从未调用。重启复验时个人发送许可已关闭，没有旧确认自动重放或新增真实供应商调用。该检查不包含在途故障，也没有导入或重启原Redis队列。

## 在途许可、来源删除与 Redis 正常重启

以下增量仍运行同一准确b987容器，使用正规JWT/API和明确合成fixture；没有修改数据库时间、lease、发送记录或预算来推动结果。

- **发送后关闭个人许可**：fixture已收件并保持响应、call=sending时，正规偏好CAS关闭allow_model_transmission。未释放fixture前，报告已成为partial、call=unknown/delivery_unknown、coverage_complete=false，没有发布建议。保留可能已交付事实及一次reservation。释放响应后重新允许发送，再重放原确认，报告不变、请求不增加；随后再次关闭许可。此例证明停止等待和本地发布，不能撤回提供方已收到的材料。
- **发送后删除新来源**：单独真实上传并解析另一份合成DOCX；该来源的请求sending/held后，删除预览明确显示可能已交付，通过显式cascade确认删除。原件、提取、报告、建议、决定和意向读取均404，旧确认也404；释放迟到响应后仍无复活，重复apply返回相同结果。额外只读SQL核对source/report/call/intent/review行均0，而对应reservation仍1；产品回执为db_absence_verified、external_delivery_state=not_recalled，不冒充外部撤回或备份/WAL擦除。
- **Redis有请求在途时正常重启**：另一份独立报告sending/held时，仅正常重启当前持久Redis容器，实际StartedAt变化并恢复healthy。fixture在重启前后仍只收到该请求一次；释放后报告complete，原确认重放不增发。再创建并确认一个新任务，实际worker成功消费并完成，证明恢复后消费路径可用。这不是Redis崩溃、AOF断电保证或旧队列备份导入。

fixture第二epoch原为0，上述四次实际请求后为4；数据库reservation从3增至7。09:33:38 UTC再正常重启app/reader/fixture/frontend，保持原JWT，四份报告的report/findings/review加preferences共13份完整JSON逐字语义相等；删除来源的七条读取路径继续404，reader认证就绪。第三epoch计数0、数据库预算7、个人许可关闭，未自动重放。

上传脚本曾错误地把创建响应限定为200，首次断言失败；随后复用同一上传idempotency key恢复已创建来源，返回200，没有重复上传新来源或改产品迎合脚本。最终五服务healthy，fixture正常运行；六个容器stdout/stderr复核未发现本次JWT、密码或两种合成key。此扫描只覆盖已知验收秘密，不代替完整敏感信息审计。

## PDF 浏览器链与异常原件

同一b987五服务中，复用正常登录得到的浏览器会话，真实上传一页明确SYNTHETIC文字PDF，再显式启动实际Redis/private-reader解析。原件SHA与上传字节一致；提取69个Unicode字符，位置证据为PDF第1页。打开规则候选后，在页面修改并确认一项手工陈述、保存r2；引用只提供上下文，不把改写当作原件事实。

浏览器单独包含已保存r2，分别打开原文、人工审阅和汇总的完整消息及JSON，再各自确认一次。原文69/69、规范审阅963/963，两个leaf与一个summary均succeeded、coverage_complete=true，三条建议全部明确SYNTHETIC。汇总绑定的两个child ID与前两次披露完全一致；不是实际模型质量证明。fixture第三epoch按1→2→3核对，数据库预算7→10，没有提升个人额度。随后关闭个人发送许可。

两项个人决定保存后，reload并**显式重开历史报告**，accepted/dismissed/pending保留；没有声称刷新自动打开报告。原文引用[0,24)与绑定文本的Unicode切片相等，继续显示PDF第1页；审阅引用明确非原件。桌面1200px、手机390×844无横向溢出，定位文字可键盘聚焦并显示3px轮廓。证据：[PDF诊断桌面](evidence/2026-11-14/full173-pdf-diagnosis-desktop.png)、[PDF原文手机](evidence/2026-11-14/full173-pdf-reference-mobile.png)。本例是英文合成文字PDF，不涵盖复杂排版、中文字体或OCR。

另通过正规API分别上传并解析四份新异常PDF，再在实际浏览器切换到各来源。全部未发布输出，output接口409；页面没有残留上一份成功原文、人工审阅或模型诊断区域。

| 合成文件 | 实际终态/错误码 | 页面边界 |
|---|---|---|
| 损坏PDF | failed / invalid_file | 提示无法读取，可能损坏、加密或格式不符，不提供替代内容 |
| 加密PDF | failed / invalid_file | 明确不提供解密；需可读取的新版本 |
| 纯扫描PDF | failed / needs_ocr | 明确需要受控OCR，不发布部分文本 |
| 文字页加扫描页PDF | failed / needs_ocr | 不把第一文字页当作完整解析 |

四例没有新增模型请求或预算。扫描件的明确拒绝已验证，受控OCR没有在本轮实现。

### 任务状态播报修复的独立范围

b987页面上述失败说明可见，但其说明段没有live region。提交`d3fe462b6`仅为现有任务说明补role=status、aria-live=polite、aria-atomic=true，复用既有状态文本，让异步排队/解析/终态变化具备礼貌播报语义；不改变解析、错误码或发送逻辑。

Node24.22.2下既有extraction.test.ts的46项全部通过，零失败/跳过；完整vue-tsc和Vite正式构建通过（构建26.14秒，既有大chunk警告保留）。构建代码与该提交的Vue文件SHA相同；构建时Git标签仍为父提交0630，不冒称产物已带d3fe标签。独立本机正式构建预览连接未改的b987容器API，正常表单登录后对又一份新损坏PDF启动解析，实际观察说明从“等待工作进程”转为失败，三项live标记保持，390px无溢出。见[失败状态手机图](evidence/2026-11-14/full173-pdf-failure-status-mobile.png)。这是DOM/可访问树语义核对，没有实际VoiceOver音频验收；完整无障碍目标仍未完成。预览服务已停止、浏览器验收空间已关闭。

浏览器脚本数次等待了不准确的文案/选择器，保存后也遇到过旧ref失效；均先检查当前页面再继续，没有重复写入。24字符引用的首次手写期望有误，随后按绑定原文Unicode切片核对；失败视图检查也改为实际结果区域和可见说明，不把“没有role=alert”等同于产品没有报错。保留这些脚本失败及修正，不改产品业务结果迎合断言。

## 镜像提交与后续配置模板

b987镜像通过nil/缺失配置安全默认关闭。镜像构建完成后，仓库模板才补入显式default-off的career_diagnosis_generation段（enabled=false、空allowlist、timeout=30），配置Go回归通过。这是可发现性补充；不能把后续模板内容、测试或提交归算成上述b987镜像已经包含的字节。实际合成启用使用前述私有YAML，不更改镜像中的默认关闭行为。

## 仍需继续

当前已有短原文+完整已保存人工审阅+汇总的受控浏览器链，以及上述个人许可/来源删除在途边界和Redis正常重启。完整长输入/多层汇总的173容器范围、全部十五路由、成员在途撤销、更多取消/断连与队列故障、非空文件卷、完整容器备份恢复及保留清理继续验收。先前host API或其他172/173恢复证据分别保留，不混作本页同一环境。

旧DeepSeek/百炼密钥尚未撤销，真实供应商调用保持关闭；真实输出、人工相关性/引用支持性、同条件Native/OpenViking质量及真实token/金额成本未验证。不据本页标记完整十项目标完成。
