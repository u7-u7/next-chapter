> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# 私有面试会话持久层冻结契约

Migration 000146，独立 session/messages/receipt。不复用 composition 的问题/排列/授权对象，不复制到共享KB。不提供生成问题写入口；测试中的synthetic SQL question fixture不是可信生成运行实现或AI验收。

## 接口

CareerInterviewRepository: Create(CareerInterviewCreate), Get(id), List(mode/status可空,limit1..100,offset0..10000), Answer(id,CareerInterviewAnswer), End(id,expectedRevision), Cancel(id,expectedRevision), Delete(id,expectedRevision), PreparedSources(id)。所有revision int64，server UUID、sequence、role、timestamps。List为历史会话（created_at DESC,id DESC，total应用筛选）；Get为{session,messages}。

Create只收mode/resume_structure_id+revision/job_structure_id+revision及服务端从UUID转换的request key hash，仓储重建全部basis。保存不调用模型。draft revision1,next_sequence1，无任何问题。首个可信完成日后才可转active追加seq1；当前无该HTTP或repository方法。

Answer收expected_revision、question_id、question_sequence、text、skipped、hash request key；只有active且最后一条为对应未回答question才写。非skip文字非空白≤8000runes，skip=true要求text精确为空。两答案竞争通过session CAS与unique(session,sequence)只成功一个；文本不可修改。返回{session,message}；samekey返回原answer及当前授权session，不代表session仍停在旧revision。不同内容/父session冲突，墓碑不重放。

End要求至少1对完整问答，无悬空问题且active；显式skip才能补全空问题，不能自动略过。Cancel允许draft/active任意位置，冻结为cancelled；这不保证远端已发送调用撤回。End/Cancel都CAS并推进revision，已终态不再次变状态；Delete可删任意状态但须CAS。最多20对/40条消息，不生成第21问，不循环修订已提交答案。

## 来源与隐私

在同一个owner/member锁事务中重读owner的旧structure snapshots，matchSources取得旧revision；重算Pins并与session.Basis完全比较。structureFind/structureLive重验实际document/version/成功extraction output及hash，从固定source拿精确Text。source.id=对应StructureID；resume原文是固定成功解析Markdown，JD是固定manual版本ExtractedText。不把原始Text称为人工更正后的claims，不拼接claim文本替代。后续发送披露必须展示真实payload。

session复合owner FK指向resume/job结构set和snapshot。000139已给snapshot(set_id,revision,tenant_id,subject_id)唯一约束；结构set又复合FK到真实version及extraction output并cascade。因此删除原件/输出会级联session及private transcript，receipt BEFORE DELETE清fingerprint/session/message目标，保留无私文anti-replay key+operation。不仅是禁止read而保留副本。删除session绝不删除源resume/JD。

原结构新增revision不自动替换旧会话，也不要求latest。成员/源撤权及缺失拒绝所有read/write；source pin不一致failclosed。PreparedSources为server-only（json:'-'）来源+transcript对象，不直接开放HTTP，也不是持久发送许可。

## 容量与完整性

每owner最多500sessions、10000receipts（含墓碑）；每session40messages；来源单份≤64000runes，问题≤2000runes，answer≤8000runes，重建模型输入≤1MiB。拒非法UTF8/控制符（允许tab/LF/CR）、bidi覆盖/隔离控制；不normalize/trim正文、不截断。限制错误不阻挡Delete隐私清理。

session mode/basis/source pins/createdAt不可变；状态与next_sequence只能合法CAS变化；messages禁止UPDATE。Question provenance与generation run FK由后续fenced generation迁移建立，本期不伪造可调用append API。未来question completion必须同事务校验run+session revision+next slot+owner+source+模型授权。

Down须ACCESS EXCLUSIVE锁且拒绝非空sessions/messages/receipts（含墓碑），避免活跃写入竞争。当前仅接口冻结，schema/repo实现与PG测试后续逐项记录；不声称已测。
