# 逐项文字改写：本地完整链路验收

基于 Draft #41 head `bfd9596a919339d0f35da03c8b479b2b0c30db4d`，设计提交 `b5f736ebb`。本次补的是此前缺失的**文字改写**，不是把已有 ID 排序重新命名。所有职业资料、账号、响应均 **SYNTHETIC**，模型为 loopback 受控夹具。没有供应商调用或真实模型质量结论，十模块目标仍未完成。

## 迁移与运行环境

- 原本机 PostgreSQL 通过既有 Colima SSH 转发65435访问；实际容器为项目既有 PG17。Docker context 的本地 socket 不可用时，沿已认证的 SSH 控制连接访问同一容器，没有重启/重建 VM 或另建数据库。
- 迁移前真实查询169 clean，未来期限内的私人 composition/interview/roadmap 活跃生成均0。停止同库旧测试 API18134/18136，并确认目标库无其他连接；两个旧容器应用使用其他数据库，未停止它们。
- 先保存私有 `pg_dump -Fc`（1,011,206 bytes）并用 `pg_restore -l` 验证 TOC 可读。该检查不等于完整恢复测试；备份在仓库外0600私有目录，不在交付中公开。
- 采用现有应用 `database.RunMigrationsWithOptions`，显式关闭 dirty 自动恢复，以环境传入连接信息；临时入口源码构建后移除，连接 secret 不进入该运行器 argv。实际库170 clean，operation/批准正文列存在；未使用 force 或新数据库。
- 最终 API18140、Vite16201、既有 Redis6415/DB12；受控模型18142。独立 `career_rewrite_generation` 和旧排序分别允许同一专用合成模型目录项；没有真实密钥。

接口与边界见 [TEXT_REWRITE_CONTRACT.md](TEXT_REWRITE_CONTRACT.md)。

## 真实来源与正式 API

通过实际 DOCX 上传、原生 private reader 提取，再保存4项已确认条目和1项已确认合成 JD 要求，创建 composition r2。原文含参与范围、否定、时间、数字3和技术名词；两项叙述为显式改写目标，项目名称/时间等上下文保持原值。

1. 旧排序操作按原协议经正式 Redis/原生模型 HTTP 成功，逐块接受并批准，版本仍不含新 operation/文本字段。
2. 独立 rewrite 以该明确批准的排序版为基线，两项生成真正不同的新文字；完整最终消息 SHA 与接收端一致。同键确认返回同运行，不再次发送。跨本人404、未选同意422、试图改写非叙述字段422；旧客户端缺 operation 的审阅/批准/版本读取409。
3. 默认两项 pending、语义固定未核实，不可直接批准。接受项目、拒绝技能并保存，完整最终稿保留技能基线、采用项目新文；再单独批准。正文预览、批准摘要、继承顺序精确一致。
4. 显式选择该文字批准版继续改写技能，前次已采用的项目文字和原排序继续保留；生成新批准版本。所有源 claim、状态和原文完全不变。
5. 另建完整布局全 `movable:false` 的 composition，仅明确选择改写目标即可得到完整 rewrite 发送预览；没有确认或模型发送，证明移动许可不被冒充为改写许可。

实际原生模型共6次：旧排序1次、API文字改写2次、故障2次、最终浏览器新改写1次。相同目标/基线可产生相同消息 SHA，故浏览器核验以新增请求次序和新增1次计数绑定，未误把早前相同 API payload 算成重复发送。

## 取消、未知与配置停用

- 夹具收到一轮改写后保持6秒，明确取消运行；迟到响应未发布 proposal，原确认键仍同一 cancelled 运行，未重发。
- 另一轮收到后关闭 socket：运行 unknown、无 proposal、delivery may have occurred；同键恢复无重发，已消费意向只返回 redacted 元数据和原 run_id。
- 同一最终 binary 另启 API18144/Redis DB13，排序与改写发送配置均关闭；能力disabled，但 consumed rewrite 仍能同键恢复原 unknown 运行，未读模型/新发请求。验证后已停止该证明实例。

## 浏览器实际链路与修复

实际登录合成账号，选择确切简历/JD版本与已保存边界。在改写历史只读查看 unknown 后，单独确认将其作为另一轮父运行；默认目标、模型、基线及同意均重新清空，不把历史选择自动当发送许可。

1. 明确选择旧批准排序基线、项目与技能两项、本机允许模型。[显式目标与基线](evidence/text-rewrite/01-explicit-targets-base.png)
2. 获取完整 system/user 消息，单独 checkbox 初始未选，提供方计数不增加；另行确认后，运行 `602a7324-c5a3-4d3b-a8b9-ad3055bdd242` 成功，新增1次消息与浏览器 DOM 披露精确一致。[完整最终披露](evidence/text-rewrite/02-full-final-disclosure.png)
3. 对照原始表述、明确基线、新文字和逐字引用，实际展开原件字符[83,138)及 DOCX block3；项目接受、技能拒绝。[对照与引用](evidence/text-rewrite/03-before-after-citations.png)
4. 保存为审阅r1，未保存选择时完整稿不会假装已更新；保存后服务器最终正文正确，批准 checkbox 未勾。[完整稿尚未批准](evidence/text-rewrite/04-saved-final-body-unapproved.png)
5. 独立批准版本 `d689ba5f-1504-4e52-81ce-0f03b7636c8b`，从应用按钮实际下载 DOCX/PDF 到本机 Downloads；两个文件正文/顺序与冻结版本精确一致。[批准及下载](evidence/text-rewrite/05-approved-and-downloaded.png)
6. 同一模型运行重新读取审阅，将项目改为拒绝、技能改为接受，保存r2并单独批准为 `268f42ac-4e4d-4386-b8a3-cc12e4901a87`；第一次批准响应直接通过完整元数据/正文校验。旧r1版本和原始条目精确不变，模型计数仍6。[正常首次批准](evidence/text-rewrite/06-first-approval-metadata-consistent.png)

真实浏览器发现并已修复的缺陷（不把早期失败算通过）：

- 新页面从历史读取终态时没有可明确选择新尝试父任务的入口；补上可见确认动作，仍不自动发送或继承基线。
- 原生 `structuredClone` 无法复制 Vue reactive proxy，导致 observed/bind 及后续状态边界异常；统一为 JSON DTO 深快照，并用真实 reactive/nested proxy 回归，移除掩盖问题的 clone 注入。
- 首次批准返回UTC `Z`，后续 PG 读取为 `+08:00`，whole-JSON 元数据校验拒绝；同键恢复已证明未重复创建。新 rewrite 创建后同 owner 事务 DB 回读，严格客户端校验不放宽，旧排序返回不变；真实PG回归覆盖首次/GET/preview整段JSON完全相等，最终GUI首次批准直接成功。

## 导出正文与视觉检查

API实际下载两个文字批准版本各 DOCX/PDF，4份均校验 MIME、私有缓存头、附件名、完整正文顺序；旧客户端无 operation 下载均409且无附件。浏览器再实际下载r1两格式，ZIP CRC/XML和PDF完整文本均与该批准快照一致。初始校验漏算旧模式标题/说明和PDF页码而失败；没有忽略正文差异，改为核对模式标题、说明、完整正文与页码。

实际检查发现新文字版仍沿用排序标题，已修复为“用户批准文字稿”及相应边界提示，正文/批准digest不变。旧模式两格式以改前 SHA golden 验证逐字节相同；未知 mode 拒绝。

使用现有 Poppler 渲染并查看全部相关1页中文文件，无缺字、黑块、重叠或裁切，时间和数字保留。示例仅4项材料，不证明完整简历/复杂分页/原版式还原。[浏览器下载PDF渲染](evidence/text-rewrite/07-browser-exported-pdf-page1.png)、[连续基线版本PDF渲染](evidence/text-rewrite/08-inherited-approved-pdf-page1.png)。

## 回归与未完成范围

- 最终全 Career 仓储273顶层PASS、0失败/跳过、171.151s；运行时已包含字面保护、模式标题与删除发送风险修正。随后 producer DB回读窄回归1项-race及export5项-race通过。
- 旧/新 generation-review-approval 链42项真实PG-race通过；审核/导出service7项-race、删除批准2项-race通过。删除预览后 claim/consume/complete/review/approve 均废旧digest；最终正文/相关行/review/slot全部0，允许保留不含正文的回执和请求账本。临时schema0。
- 新domain/native与旧compose/native完整-race及vet通过，含4种实际原生请求格式、单次并发permit、精确引用/Unicode/容量/基线/语义未核实反例；新增逐项数字/邮箱多重集保护不借用其他条目或JD，不能当作事实等价验证。
- DOCX/PDF/export模式17项-race通过，旧文件golden保持。handler/service/router/container相关-race、config/catalog检查、受影响vet/gofmt/diff-check和最终binary均通过；具体最后命令结果以交付记录为准。
- 最终递归全部Career前端594/594通过（0失败/跳过，8.21s），完整类型检查与最终生产build通过（最后文案构建29.26s）；真实浏览器缺陷另列，不能只用单测替代。
- 迁移脚本移除密码/连接URL日志、Python代码插值和显式TLS降级；23项离线脚本回归和bash语法通过。CLI仍有-database argv局限；本次真实迁移用应用库的私有env运行器，未把凭据放argv。

机器结果见 [text-rewrite-results.json](evidence/text-rewrite-results.json)。真实供应商改写质量、人工语义支持性/反例标注、完整移动/无障碍/故障矩阵、忙碌恢复/容器发布及原件删除后的完整全产品恢复仍未完成。未声称引用、数字规则、用户采用或合成夹具证明事实真实；十模块目标保持未完成。
