# Career API v0.8 — 私有向量查询与混合检索

2026-11-05。在 [v0.7 发布](API_CONTRACT_V0_7.md) 上增加 query 独立同意、精确 pgvector
检索、原生 owner BM25 排名融合与知识页操作。能力可用只说明本地链路与配置就绪，
不证明真实提供方连通、模型质量、答案质量或录用概率。问答/Agent 仍未接入。

## 确认与接口

前缀 `/api/v1/career/knowledge`，仍要求当前有效 typed web_user、租户与精确成员关系。
管理员和机器 key 不获得跨用户读取，全部响应 private/no-store，正文与提供方错误不入日志。

| 方法与路径 | 内容 |
|---|---|
| GET `/queries/capabilities` | `available/hybrid/reason/models`，复用独立 embedding 配置与实际私有凭据 |
| POST `/queries` | 严格完整 JSON `{selections:[{policy_id,generation}],model_id,query,mode,top_k}`；创建预览，不发送 |
| GET `/queries` | 当前 owner 最近 20 次仍可授权重建的查询；不调用模型 |
| GET `/queries/:query_id` | 当前授权下的文本/来源/目的地预览与持久状态 |
| POST `/queries/:query_id/confirm` | 严格 `{approved:true,idempotency_key:UUID}`，最多发送一次查询 |
| GET `/queries/:query_id/results` | 从已保存查询向量重做授权检索与引用；不发模型、不加预算 |
| GET `/embedding/sources/:policy_id/progress?model_id=...` | 当前模型空间完整进度、下一批 offset、该模型最近 20 个发布回执；无模型时仍能读 owner 回执 |

selections 为 1–20 个唯一、active generation=1 的确切授权来源；top_k 为 1–20。
query 保留输入原文，不能为空白、超过 4096 UTF-8 字节、非法 UTF-8 或带 NUL。
mode 只接受 `vector | hybrid`。混合模式同时要求关键词部署开关、维护器与实际语料
就绪，不会暗中降级为另一模式。禁止客户端传 owner、URL、维度、向量或模型摘要。

预览逐字展示 query、所选版本、模型与接收方，有效期 5 分钟。**只发送这段查询文本**，
不重新上传来源原文；query/document 的原生输入类型分别设置。已保存发送偏好、密钥
或来源向量，均不代替这次确认。查询使用同一个完整冻结模型空间（含维度、wire 设置
与个人凭据修订）；来源未完整生成或空间变化时拒绝，不能混排旧向量或补造结果。

确认在同一 owner/source/member 事务内重新核验来源、全部向量范围/哈希、凭据绑定、
偏好及额度，创建 `embedding` 请求 reservation 并切换 sending，再于事务外调用原生
单次客户端。与发布共用日额度，每个实际 query 请求独立计 1 次；没有重试、拆批、
重定向、连接 replay 或隐式新请求。回执不明、取消和配置变化保守 unknown，不退款。
相同 query ID 再确认只读原结果；未知后必须新预览/确认才能新发。

## 检索与排名

- 来源为真实持久 `public.vector` 数据，查询向量保存在专用 `career_private.query_vectors`。
  无扩展/私有表时不可用，不回退 array、共享 KB、内存向量或演示响应。
- 从所选 active 来源重新生成有效 512-rune/64-overlap 范围，对照每一个持久向量的
  policy/generation、owner、模型空间、维度、范围、片段哈希与成功发布回执。缺片段
  不能当作完整来源；完全空白片段仍按 v0.7 的明确规则跳过，不改原文编号。
- SQL `MATERIALIZED` 候选集先限制 tenant/subject、所选 policy/generation、同一完整
  模型空间和成功发布状态，再做精确 `<=>` 距离、稳定排序与 limit。没有共享 ANN 候选
  集或 BM25 跨 owner 统计。当前是有明确上限的精确扫描，不宣称 HNSW/近似索引或无限规模。
- 向量路固定最多 20 候选，按余弦相似度 `1-distance` 排序（-1–1，不是准确率）。
  混合模式另取已验证原生 owner BM25 20 候选，采用固定 `sum(1/(60+rank))` RRF。
  只融合名次，不相加不同尺度原始分数。相同分数按 policy UUID、原文范围稳定排序。
- 响应带 `ranking/candidate_limit` 和每个 hit 的 `citation/vector_rank/cosine_similarity/
  keyword_rank/keyword_score`。vector 模式 citation.score 为余弦，hybrid 为 RRF 值。
  引用由原件重建，范围、quote、哈希和当前成员/来源在返回前再次核验。

result 含 query 持久视图、`available/reason/ranking/candidate_limit/hits`。
已保存查询向量不等于结果当前可用；模型变化、索引/维护暂不可用时不提供旧命中，
可在恢复后免费重读。权限或来源失效则返回不可访问，不把历史结果当作新授权。

`/knowledge/capabilities` 的 vector/hybrid 只有实际 query 服务就绪才开启；keyword
仍独立遵守原开关。不能借 vector=true 放行已停用的关键词发布或检索。

## 生命周期与恢复

163 新建 owner 查询文本/同意/状态、确切来源依赖和私有查询向量。查询内容不上普通
知识库、共享 chunks、原生会话或 OpenViking。成员/用户/租户快照改变会清除派生查询。
删除或撤销**任一**选定来源，使整次查询及文本/向量级联失效，不默默缩小选择集合。
请求 reservation 独立保留；数据库行清除不证明备份/WAL/提供方副本已擦除。

每 owner 最多保留 1,000 条 query；只回收过期未消费预览，消费历史不自动抹去。
sending 超过 90 秒后读取变 unknown，重启/轮询绝不自动重发。DOWN 有查询/来源依赖
时拒绝；budget 表不随 query 删除。163+ 离线恢复安静检查另外拒绝活跃 query 预览和
在途 query，仍不冒充繁忙恢复已实现。

UI 可明确选择模型/来源、逐批预览/确认、查询单独确认、读取进度/回执、最近查询
恢复与原文定位。所有载入/恢复再次验证 scope、版本和结果形状；来源失效同时清理
子面板和父页面的原文弹层。旧未知关键词发布新增关闭本地预览入口，不撤销或假定
已建立授权不存在，不会暗中重发模型。

## 直接浏览器证据

隔离环境：API 18086、Vite 16179、独立 Redis 6401、专用 QA 数据库，原 16173/profile
草稿未操作，原应用数据库未写入。原生真实账号注册/登录、JWT 与 API 均真实；资料
全为可辨识合成 JD，模型是 18088 本机确定性受控协议服务，不是真实 embedding 质量。

1. 复制旧验收库的 BM25 OID 身份被正常保护拒绝，未按名字接管或停用 guard；保留
   该边界记录。随后使用全新合成账号/租户建立正常私有语料，浏览器保存 JD 版本、
   授权发布原文，均真实落库。
2. 原文预览前后受控服务 0 请求；明确确认后 pgvector 1/1 与请求事实 1。
   query 单独预览仍 1；确认混合 query 后恰好 2 请求、2 输入、2 预算。
3. 实际 API PID 重启、页面刷新，从最近查询恢复同一 ID 的混合结果，读取引用并
   重新核验原件版本、字符 [0,67)、Unicode/emoji/组合字符高亮；请求计数仍 2。
4. 实际 390×844 视口已生效，documentWidth=390；结果可读无水平溢出，Tab 从引用
   按钮移到下一表单控件；桌面浅/深主题检查，最后重置视口与主题。只代表本页指定
   路径，不替代十五路由全量响应式/无障碍验收。
5. 使用正常 API 撤销该合成 policy 后，旧 query 与 result 均 404。三个派生行集为 0，
   两次预算保留，服务计数仍 2。关闭 QA 发送许可；源内容未传到真实提供方。

![发送前披露](evidence/2026-11-05/hybrid-source-disclosure.jpg)
![手机结果](evidence/2026-11-05/hybrid-mobile-results-390.jpg)
![深色结果](evidence/2026-11-05/hybrid-dark-results.jpg)

本轮发现并修正提示框横向挤压、成功后残留“未调用”文案、历史入口缺失及父层旧引用
未清理；记录实际失败后复验，不以截图/受控规则向量冒充真实语义质量。

仍待：完整 Knowledge Agent/引用问答、真实安全换新后的百炼/DeepSeek、人工标注质量、
同条件 OpenViking、规模/并发/成本、完整新容器与备份恢复、十五路由最终验收。

后续164的独立引用问答发送、预算与生产API见 [v0.9](API_CONTRACT_V0_9.md)；
不改变本版本检索/embedding独立同意，不等于问答UI、完整Agent或真实质量已通过。
