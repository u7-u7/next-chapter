> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# 手动求职记录 / 面试、Offer 与待办：冻结存储契约

这是用户手动记录，不会向公司投递、访问岗位URL、发邮件、同步日历、调用模型。阶段/完成状态是用户自述，不证明外部事件发生。列表和看板共享同一数据源，允许显式阶段回退纠错。

## 数据

ApplicationFields: company/role 必填非空白 1..200 Unicode字符，city<=100，notes<=4000；stage=saved/applied/interview/offer/accepted/rejected/withdrawn；applied_at 为可空RFC3339时间，内部/输出UTC。ID/revision/created_at/updated_at均服务端生成。不会把stage推断成实际已投递，不自动填时间。

ItemFields: kind=interview/offer/todo（创建后不可变）、title非空白1..200、notes<=4000。三个嵌套对象 interview/offer/todo 必须恰有一个非null且与kind一致，其他省略或null，不允许跨kind对象：
- interview={starts_at,ends_at,timezone,location,status}；起止RFC3339必填且结束>开始，timezone为已加载有效IANA区（拒绝Local及裸偏移；UTC允许），location<=500，status=scheduled/completed/cancelled。时间是绝对时刻，timezone用于显示，DST歧义由客户端明确offset消除。
- offer={details,deadline,status}；details<=4000，deadline可空RFC3339，status=pending/accepted/declined/expired。
- todo={due_at,status}；due_at可空RFC3339，status=open/done/cancelled。

保留输入正文，不trim/改写；空白必填、非法UTF8、NUL及非换行/tab控制符拒绝。所有时间限制为公元1..9999，UTC微秒精度持久化；精度规则必须向客户端明确，不能在判断两请求幂等时不一致。

## 仓储接口与并发

CareerApplicationRepository：List(stage可空,limit,offset)/Get/Create(fields,keyHash)/Update(id,expectedRevision,fields)/Delete(id,expectedRevision)；ListItems(appID,limit,offset)/GetItem(appID,itemID)/CreateItem(appID,fields,keyHash)/UpdateItem(appID,itemID,expectedRevision,fields)/DeleteItem(appID,itemID,expectedRevision)；History(appID,limit,offset)。分页limit1..100 offset0..10000，稳定updated_at DESC,id DESC（history为created_at ASC,id ASC）。List total为当前stage过滤后owner总数；空stage是全部owner总数。

所有方法双层scope与事务内活动membership锁、owner串行锁；跨域404。更新/删除独立CAS，item更新不隐式推进application revision，也不自动变阶段。历史只记录entity/action/kind/id/revision/from_state/to_state/time，不复制私有正文，不能当内容回滚版本。

Create key由service将canonical非零UUID SHA256，repository不接受用户owner。相同key+规范化相同输入返回已存当前对象；不同内容/操作/父记录冲突。删除后opaque tombstone保留，禁止同key复活。item删除保留不含正文的event；整个application删除级联items/events，receipt清私文fingerprint与目标ID，保留无私文key/operation墓碑。不触碰简历/JD。

## 容量与边界

每owner最多500 applications；每application最多200 items、2000 history events；每owner最多10000 create receipts（含墓碑）。普通创建/更新满额明确容量错误，不静默删除历史；单条item隐私删除不受普通history上限阻挡，仍追加删除事件（最多剩余200活跃items，对应最多额外200事件）；聚合删除始终可执行以释放活动数据，但不会清理幂等墓碑。详细保留/墓碑清理后续需另定，不暗中重用旧key。所有新写入原子附加history；删除聚合本身不保留私人历史。

migration000145专属此模块；复合owner FK、事件不可变、SQL字段界限、owner索引、down显式锁并拒绝非空。无runtime/HTTP/UI在此slice。后续service严格JSON拒绝额外/重复/null必填字段，UUID/key/时间验证；拒绝客户端id/revision/timestamps/owner。
