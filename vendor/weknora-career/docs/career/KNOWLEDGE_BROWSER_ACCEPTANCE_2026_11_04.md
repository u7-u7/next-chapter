# 私有原文检索的真实服务与浏览器验证

日期：2026-11-04。全部内容为明确标注 SYNTHETIC 的既有 PDF/DOCX 验收原件；真实
原生提取结果已在此前解析验收持久化。本轮读取准确版本/run，没有用 HTTP mock、
SQL 伪造提取结果或注入浏览器身份来替代页面流程。

## 实际流程

- 使用既有真实登录状态打开独立验收 tab，未离开或覆盖原有档案草稿页。
- PDF：原件版本 1 → 确切 v2 成功提取 → 完整原文预览 → 明确授权发布 → 选择该
  来源检索 Python → 实际原文返回 → 再次读取来源验证 → PDF 第 1 页及原文高亮。
  [桌面截图](evidence/2026-11-04/knowledge-pdf-native-reference.jpg)。
- 改查不存在的 canary，显示无匹配，不制造答案。打开撤销确认后点取消，授权仍已
  发布；再次明确确认撤销后旧结果立即清除，先观察“清理待验证”，后台随后达到
  “在线清理已验证”。原始 PDF 保留，没有删除已有验收原件。
  [pending](evidence/2026-11-04/knowledge-revoked-pending.jpg) /
  [verified](evidence/2026-11-04/knowledge-revoked-verified.jpg)。
- DOCX：固定原件版本/run 授权与检索，返回原始中文/emoji 范围，引用定位到第 1、2
  个正文块；[实际引用](evidence/2026-11-04/knowledge-docx-native-reference.jpg)。
- 390×844 宽度检查页面 scrollWidth=clientWidth=390；完整原文、选择与按钮可见，
  临时 viewport 已恢复。[手机截图](evidence/2026-11-04/knowledge-mobile-reference.jpg)。
  切到深色检查后恢复原浅色设置；[深色截图](evidence/2026-11-04/knowledge-dark-reference.jpg)。
- 实际终止验收 API 进程并以不同 PID 重启。PG 158 时 corpus/index 身份和一个活跃
  片段保持，浏览器刷新后重新选择，使用 Enter 键检索并重新打开同一 DOCX 引用。
  [应用进程重启后](evidence/2026-11-04/knowledge-app-restart-docx-reference.jpg)。
- 后续原生回归捕获 REINDEX-only 的旧快照统计残留；159 修复后再次启动真实 API，
  自动将旧 corpus 置为待修复并完成可见 heap 重建。运行库达到 159/dirty=false，
  当前存活片段的 ID/来源/片段 hash 摘要不变，索引代次与文件摘要确实改变，待修复
  数为 0/1。浏览器再次重新检索/核对 DOCX，
  [159 最终引用截图](evidence/2026-11-04/knowledge-visible-heap-docx-reference.jpg)。

## 分开的证据与未测项

- 新原生 HTTP 测试实际组合 handler/service/仓储和后台循环，验证手写 JD 发布 /
  同键重放、同/跨租户拒绝、关闭搜索仍可撤销、原件删除经后台清理、成员快照过期
  的元数据脱敏与可撤销、工作循环退出后的 unavailable。这里身份为合成 typed context，
  与上述真实浏览器登录证据分开记录。
- 页面单测覆盖原文 Unicode 范围/hash/basis、撤销刷新清引用、拒绝后迟到响应、未知
  发布固定请求、身份变化清除和依赖不可用时禁止缓存 ready 回退。
- 原生 corpus/清理/旧快照/159 迁移回归与普通 PG 迁移/连接更换分别记录在维护文档；
  当前完整检查结果与准确提交/CI 在 PR 中核对，不把本地代码保存写成 GitHub 交付。
- 尚未验证：浏览器文件 JD 与手写 JD 的完整组合矩阵、跨用户 UI 切换、长列表分页、
  网络故障的浏览器矩阵、完整键盘/无障碍、数据库/容器/Redis 真正重启、备份恢复、
  并发容量/延迟。应用 PID 重启不等于这些测试通过。
- 当前仅私有简历/JD 原文关键词路径。通用技术资料、持久向量/混合、真实模型引用
  问答、Knowledge Agent、OpenViking、人工质量及全部十项任务继续未完成。

运行日志、受限数据库快照、PID 与摘要证明在用户本机 0600 验收目录保存，未上传
真实凭据或认证会话；仓库只保存合成材料页面截图与范围说明。
