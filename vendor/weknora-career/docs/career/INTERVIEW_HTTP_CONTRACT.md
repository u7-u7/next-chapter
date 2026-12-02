> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# 私有面试会话 HTTP 契约

当前CRUD及独立生成的实际HTTP/浏览器、Redis与冷重启范围见[174故障验收](INTERVIEW174_FAULT_ACCEPTANCE_2026_11_15.md)及[全量台账](ACCEPTANCE_STATUS.md)，真实供应商质量和完整矩阵仍待。

前缀 /api/v1/career/interviews。仅私人 Web 用户；这些会话CRUD本身不发送到模型，生成另需独立intent/确认；不生成固定假问题或评分，不外投，不读写共享KB。源结构revision范围1..CareerStructureMaxRevisions（当前50）。

| 方法 | 路径 | 请求 |
|---|---|---|
| POST | 集合 | mode,resume_structure_id,resume_revision,job_structure_id,job_revision,idempotency_key |
| GET | 集合 | 可选mode/status/limit/offset |
| GET | /:session_id | 无query |
| POST | /:session_id/answers | expected_revision,question_id,question_sequence,text,skipped,idempotency_key |
| POST | /:session_id/end | expected_revision |
| POST | /:session_id/cancel | expected_revision |
| DELETE | /:session_id | expected_revision |

所有写字段必填非null，拒未知/重复键/尾随JSON/无效Unicode；所有单条GET和写禁止query。UUID与幂等key必须canonical非零UUID；service哈希key后才调用仓储。question_sequence为奇数1..39，CAS revision正整数。mode=tech/project/behavior/hr；status=draft/active/ended/cancelled。非skip正文非空白≤8000字符，skip正文必须精确空串；不trim、不截断，拒控制字符和bidi覆盖/隔离，复用领域验证规则。

Create body4KiB；Answer64KiB；End/Cancel/Delete1KiB。List默认limit20/offset0，上限100/10000，拒未知/重复/空值/无效query。

Create201 data={session,messages}；Answer201 data={session,message}；Get200 view；List200 data=[session],total；End/Cancel200 session；Delete200 data=null。统一success envelope，404不区分跨域/不存在，409为CAS/状态/幂等冲突，422参数/容量（reason=interview_capacity_exceeded）；未授权401/403。所有回应no-store，原文及底层错误不进入日志。

Create只生成draft且messages为空，不启用问题生成。每次repo事务核对owner、活动成员、固定来源。Get可能包含私人问答，前端仅文本渲染。Answer幂等旧key允许返回原answer及当前授权session，service不额外用终态截断。End需已有至少完整一对且无悬空；Cancel不是远端调用召回。Delete只删会话相关私文并保留anti-replay墓碑，不删源。

公共service只声明以上7操作；绝不包含PreparedSources、AppendQuestion、模型调用或评分接口。HTTP源码可接线但不代表真实AI面试可用；真实PG、鉴权/隔离、严格请求和浏览器验证完成前保持未验证标记。

历史初始源码切片记录（不是当前未执行声明）：7路由/service/handler/DI及合成double测试已实现；service/repository共用types.InterviewTextValid/InterviewModeValid，源revision使用真实常量，不复制bidi规则。公共接口反射测试明确排除PreparedSources和AppendQuestion。请求与服务层测试不等同真实PG→HTTP联调，更不等同JWT浏览器或模型验收；本工作树尚未编译/执行测试。后续PG联调须加载原始136 owner-lock/source依赖、结构snapshot依赖及146，不以伪造schema绕过生产授权。
