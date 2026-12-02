# Native 私有索引实施清单

依据：[实现细化](2026-11-04-native-private-index-design.md)与完整十项交付计划。
下面的局部验证不替代原始目标中的向量/混合检索、问答、Agent、真实质量或部署验收。

- [x] 真实 pg_search 统计隔离正/负对照、中文分词、提交删除后重建探针。
  后续 held-snapshot 回归发现单独 REINDEX 不足；159 使用可见片段 heap 重建，
  并对全部历史语料安排持久修复。旧探针通过不再作为单独 REINDEX 的充分证明。
- [x] 157 语料注册、owner/hash/FK/目录约束、持久物理清理队列和生命周期触发。
- [x] 普通 PG 空迁移/回滚与实际 ParadeDB 本地存储验证，包含未知依赖回滚、租户
  删除后任务保留、改名不可冒充删除、物理对象仍在时拒绝完成，以及同范围 vet。
- [x] 新 native CI 上传并核对准确提交、固定实际引擎版本、必需用例零跳过。
  `dc32a0ce5` 的 [native 41833940832](https://github.com/u7-u7/weknora-career/actions/runs/41833940832)
  与 [backend 41833940988](https://github.com/u7-u7/weknora-career/actions/runs/41833940988) 已通过；本增量准确提交另核。
- [ ] 专用发布仓储/服务：活跃成员与原始来源前后复核、Unicode 原文片段、幂等和
  容量/取消/超时；不使用 SEARCH 回调写入，也不暴露客户端 namespace/owner。
- [ ] 原生 owner 子索引检索：排序/limit 前限定选择、generation/hash，原文引用还原，
  最终授权验证、错误/日志抑制与无证据状态。复用原生 SQL 能力而非 ILIKE。
  发布/检索仓储已实现并进行本地实际引擎验证，见 [内部契约](../career/NATIVE_PRIVATE_INDEX_RUNTIME.md)；
  现已接入 [HTTP/页面](../career/PRIVATE_KNOWLEDGE_HTTP.md)，默认关闭；完整类型/并发/错误矩阵仍待验收。
- [ ] 真实后台租约执行器：源删后重建与验证、原关系安全移除、错误重试、迟到租约
  不得操作新对象、断线/重启恢复；从未发布与在线验证分别记录。
  158/159 与维护仓储/循环已实现并接入 ResourceCleaner，真实可见 heap 重建、租约、
  失败回滚、实际 API PID 重启及历史修复通过；[证据与限制](../career/NATIVE_PRIVATE_INDEX_MAINTENANCE.md)。
  数据库/容器重启与完整恢复矩阵仍待验证。
- [ ] 复用 154 已有文件 JD 绑定并补齐发布/引用流程；扩展完整私有资料类型的授权和
  来源删除，不能将现有形态误当成已支持技术资料、公告或全部面试材料。
- [ ] 严格私有 HTTP 与真实页面：显式来源授权/发布、引用定位、空错重试、同/跨租户、
  管理员隔离、源删/撤权/重启、原生平台回归。
- [ ] 持久向量/混合索引与安全 embedding 发送授权、模型指纹、预算、变更重建。
- [ ] Knowledge Agent/引用问答与人工质量数据；完整计划中的 OpenViking、同条件
  评测、干净部署和恢复验收继续保留。

待实现时保持旧 unavailable gate 与未注册生产路径；所有新可用声明需以同范围
真实引擎、当前授权和实际物理清理证据为依据。
