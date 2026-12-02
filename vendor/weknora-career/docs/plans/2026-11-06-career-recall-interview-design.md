# 召回候选到面试模型：独立消费许可

延续已批准的十模块设计，复用167查询和原面试最终披露/原生worker。查询成功不自动选择，不自动发送模型；浏览器明确选择当前候选后，服务端生成完整最终消息，用户另行确认。

fresh选择必须来自本人当前成功、未过期query中实际返回的候选，且projection/memory/revision/purpose/recipient一致。最终预览冻结准确canonical正文和projection许可，不依赖之后会被TTL清掉的query。预览固定发送范围，**网络许可直到用户明确确认才产生**；确认/发送/在途/发布仍重新验证grant、身份、来源和期限。query删除不等于撤销另一个已预览的发送范围，projection撤销则直接阻断使用。

为避免一个memory的多个历史grant被合并丢失，使用三份不可变补充来源关系（intent/run/session）而不是覆盖原memory links或在候选里塞远端正文。复用原memory link FK级联和个人DB；query无FK，只保留审计ID。已发送历史本人可读，未来同会话再次发送必须检查所有历史grant，不能通过去掉当前选择来绕过撤销。

旧nil/manual最终消息和JSON保持，recall元数据有独立wire指纹。仓储从可信部署配置注入currentrecipient，浏览器不能提交正文/期限/指纹作为权限；期限取原intent/run上限与最早grant期限。168非滚动迁移，必须停止同库旧API/worker，避免旧API忽略新增历史来源。

验证采用真PG、真实官方OV/私有解析/Redis、本机受控模型与实际登录浏览器；五分钟query到期后独立模型确认、在途撤销不发布、来源删除、字节级最终消息分别取证。真实质量、原生通用purpose/TTL、其他消费端及摘要/缓存清理继续保留。
