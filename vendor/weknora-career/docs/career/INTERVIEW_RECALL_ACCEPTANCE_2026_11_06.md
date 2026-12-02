# 召回到面试上下文：实际验收

日期2026-11-06，对应[桥接契约](INTERVIEW_RECALL_CONTEXT.md)。全部资料/回答/模型响应是合成测试数据。官方OpenViking0.5.3提供实际RAGFS/vector查询；18126是隔离的本机受控模型接收端，不是真实供应商/质量分。

## 环境与非滚动迁移

沿用现有本地synthetic research PostgreSQL，不新建DB。只读确认version167/dirty=false，interview queued/running、answer/agent/embedding/recall发送中及extraction活动任务均为0。逐一验证旧listener对应本任务缓存目录中的API二进制，SIGTERM并确认PID68115/30035/59516和端口18120/18102/18118消失；可观察exec终态0。其他DB的18112服务未升级或停止。

新专用API18124/Vite16193、Redis DB7和本机模型18126。标准迁移、AUTO_RECOVER_DIRTY=false得到168/dirty=false及补充来源表，随后恢复AUTO_MIGRATE=false。不是手工改版本或AutoMigrate。新模型只指向loopback合成服务；没有真实密钥/付费调用。

实际生成DOCX上传→独立Docker私有解析桥18111→成功提取→保存规则候选修订；手写合成JD保存独立修订。面试使用这些绑定版本的成功原文，不通过SQL伪造source/question。0确认条目明确展示，未把候选确认数当资历核验。初次选错Python环境缺python-docx，在读取文件前失败；改用既有docreader/.venv，不增加包或放宽解析边界。

## 正式HTTP与受控接收端

- 独立query成功后创建模型预览，最终selected含准确query/projection/purpose/UTC期限和canonical正文；未批准模型发送时接收端没有请求。另一实际测试登录不能确认该intent。
- 删除query后，同一个已冻结模型预览仍能独立确认并成功。接收端记录的model_input和完整messages SHA逐字等于冻结披露；query文字没有带入模型。
- 对新会话先建立可用预览作为正控制；query删除且grant仍ready时，新的同候选选择拒绝。投影在确认前撤销，同一模型intent确认拒绝且无新增请求。
- 真实成功问题后提交合成回答，取得带historical.recall_grants的可用追问预览。撤销grant后，**相同会话修订/相同操作**的新预览和旧预览确认均拒绝；先前输出仍为本人只读。
- 测试harness最初将answers成功期望写成200，实际201且已提交；之后只读恢复现有会话/唯一运行，没有重复回答或生成。拒绝证据使用可用正控制，未把修订冲突冒充授权拒绝。
- 另一次明确memory级联预览包含已发布依赖会话；apply后memory/session404，SQL核对三种补充projection link均0，projection outbox仍可读。不是仅断言根行不存在。

## 真实查询TTL与在途撤销

单独创建成功query，真实等待到创建后275秒再建模型预览；实际五分钟到期并确认query404后，独立冻结预览确认仍成功、接收端仅一次精确消息。新会话再用已过期query选择候选拒绝。没有修改DB时间、期限或调度来代替等待。

在途撤销用另一个grant/query/会话：接收端先实际record received，按一次性故障保持8秒；随后撤销grant。运行最终unknown、delivery_may_have_occurred=true、会话0问题、output409。8.5秒后再核对仍不发布。接收端记录socket_write_completed，**它不证明应用读到了响应或远端已取消**；此结果证明迟到socket写不能恢复授权/发布，不冒称撤回已发生的发送或费用。

## 真实登录浏览器

- 选择实际保存的DOCX/手写JD修订，创建空草稿，不自动生成或发送。
- 面试内选ready grant→准确query预览，checkbox初始未选，单独同意才调用OV；模型接收端仍没有新请求。见[query-preview.png](evidence/recall-interview/query-preview.png)。
- 候选不会自动选择；点击“选择给本次面试预览（不发送模型）”后才增加召回pin，手选/召回合计上限5且不重复。
- 获取完整最终system/user消息：准确recall元数据、当前正文、真实绑定原文；另一份模型checkbox初始未选、按钮禁用。见[model-preview.png](evidence/recall-interview/model-preview.png)。
- query实际到期，UI禁止新预览但保留独立模型许可。query截止18:46:38.710398UTC；浏览器在其后且模型intent截止18:49:24.412601之前明确确认，运行d8c2de9f成功。
- 本机模型接收端恰一次model_input/messages SHA等于页面实际DOM pre披露，产生1条服务器问题。读取原文后逐字区间[0,20)核对通过；literal b标签按文字显示，不当推理正确性。见[generated-question.png](evidence/recall-interview/generated-question.png)。
- 显式刷新当前会话后r2/active，显示真实问题和空回答框；没有自动作答。独立模型接收端本轮共5次received（含4个HTTP用例和1次浏览器），均为本机合成响应，不是质量/能力证据。

## 自动检查与边界

- 真PG Career仓储251顶层PASS、0失败/跳过，122.743s；六项桥接-race PASS、0失败/跳过，12.349s。覆盖多query历史、fresh/frozen区分、身份/用途/接收方、撤销/真实2秒期限、SQL守卫、期限裁剪、来源级联和拒绝非空down；临时schema0。
- infrastructure/careerinterview + application/careerinterviewmodel完整-race：31顶层PASS、0失败/跳过；四原生API×manual/recall共8种实际请求组装逐字等于冻结消息。旧nil/manual JSON与静态协议SHA golden保持；新metadata使用不同wire指纹，不开放引用authority。
- 受影响handler/service/container面试测试通过；同范围repo/service/model/domain/handler/container/router/types/interfaces vet通过；gofmt/diffcheck和API构建通过。
- 前端75项相关测试PASS，完整type-check与生产build通过（7087modules/23.84s，既有大chunk提示）。包含metadata从最终messages丢失时拒绝、延迟手选GET与召回同一memory的互斥及查询TTL不撤销冻结模型许可。

父Draft#37准确head a616929475fba8dc371a97ebeb01500de1b2c961 / merge89f0a299771e7c85ca07c867ddd2bd9976ac9587的三条CI均成功。完整日志：frontend519+10主题通过/构建52s；backend1591顶层PASS、0失败/跳过、verify_career完成；native90项required gate零失败/跳过。它不代替本桥接新head CI。

机器证据见[recall-interview-results.json](evidence/recall-interview-results.json)。未证明真实模型多轮质量、全部十五路由、原生通用记忆purpose/TTL、其他消费端、已生成摘要/缓存/备份擦除、同条件人工评测及完整崩溃/恢复。完整十模块目标继续保留。
