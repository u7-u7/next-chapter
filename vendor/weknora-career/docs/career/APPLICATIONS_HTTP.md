> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# 手动求职记录 HTTP 接口

前缀 /api/v1/career/applications，全部为私人 Web 用户操作；不外投、邮件、日历同步、模型调用或 URL 抓取。所有文本只作为用户手动记录，不证明外部事件发生。

- GET 集合：stage?、limit?（默认20，1..100）、offset?（默认0，0..10000）；响应 {success:true,data:Application[],total}，total与过滤条件一致。
- POST 集合：company/role/stage/idempotency_key 必填，city/notes 可省略（不得null），applied_at 可省略/null；返回201单条。
- GET /:application_id：单条，无query。
- PUT /:application_id：完整替换fields，expected_revision 必填且≥1，不带idempotency_key；返回200单条。看板拖拽必须携带未改动字段和当前revision。
- DELETE /:application_id：严格JSON {expected_revision}；200 {success:true,data:null}。
- GET/POST /:application_id/items；GET/PUT/DELETE /:application_id/items/:item_id。
- GET /:application_id/history，分页同集合，返回 {success:true,data:Event[],total}。历史仅事件事实，不提供正文回滚。
- item POST 必填kind/title/idempotency_key及匹配嵌套对象；PUT必填expected_revision替代key。notes可省略但不得null。非匹配对象仅可省略/null。匹配status必填；面试starts_at/ends_at/timezone必填，location可省略；offer details可省略，deadline可空；todo due_at可空。
- 所有单条查询和写入禁止query；分页query拒未知/重复/空值/解析错误。

严格重复键、未知字段、必填null、尾随JSON、非canonical UUID及owner/id/系统时间注入均拒绝。删除必须CAS，不自动重试。400/422表示输入问题，404不区分跨域/不存在，409表示CAS/幂等冲突，403无权限；容量422安全reason=application_capacity_exceeded。

时间必须RFC3339（显式Z或offset），保存/输出UTC微秒精度。嵌套字段及文本边界复用types.NormalizeApplicationFields/NormalizeApplicationItemFields，与repository一致。幂等键是canonical非零UUID，仅service哈希；未知结果重试必须同body同key，不应编辑后沿用。归一化不得trim/改写用户正文。

runtime注册11条路由，Viewer守卫与API key拒绝；日志/响应沿Career私有no-store规则。实际dig、service、handler、机器密钥测试源码已补；此工作树未编译、未执行测试。需与storage/UI集成并完成真实PostgreSQL、浏览器验证；不能宣称投递全功能完成。


## 页面时间提示

事项列表依据当前设备的绝对时间，约每分钟重新计算提示，刷新读取后也重新计算。
未完成待办（open）与待决定 Offer（pending）在截止前 24 小时内显示即将到期，
到达截止时刻后显示待核对处理；已完成、取消、接受、拒绝或手动过期的事项不提示。
已安排面试（scheduled）区分开始前 24 小时、已到开始时刻、结束时间已过，
不据时间推断完成、缺席或企业结果。只使用明确带时区的有效时间，未设时间不提示。

这些提示仅存在于当前页，既不写回状态，也不修改 revision、历史或投递时间，
不发送站外消息或同步日历。设备时钟错误和后台计时器节流会影响提示及时性；
原始绝对时间与时区仍明确展示。完整通知调度不能据此记为完成。
