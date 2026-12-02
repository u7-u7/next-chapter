# Career 架构

## 基线与复用

上游 `Tencent/WeKnora`，基线提交 `40192ace214ca046a86b590d69c1fe7286f3423e`。保留原 Go module、Vue 3/TypeScript/Vite/TDesign、Python 文档解析、PostgreSQL 与上游服务分层；不把私有职业资料自动复制进共享知识库。

```
Career Vue 页面
  → Gin private web routes / handlers
  → application services
  → owner-scoped PostgreSQL repositories
  → 原生解析客户端 / 显式同意的受控模型运行
```

所有私有请求绑定 tenant + authenticated subject + 当前有效会员关系。长任务保存来源版本、执行状态和投递风险；未知发送不得自动重投。模型输出先经过结构和引用约束，再由相关流程明确确认。

记忆→面试使用不可变最终发送披露。已发布派生内容有来源依赖；删除需服务端完整影响图、CAS 和显式同意。只保留防重放所需的不可逆不含正文骨架，不把隐藏 DTO 当作删除证明。

## 尚未开放的能力

原生 WeKnora 的共享 RAG 能力不表示 Career 私有检索已完成；相关个人授权、实际索引统计隔离和运行验收仍有缺口。OpenViking 是计划中的可插拔增强，不是已经部署或通过效果验收的替代检索层。

完整功能状态和运行限制见 [README](../../README.md) 与 [验证范围](VERIFICATION.md)。
