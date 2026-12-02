# 同批次逐案对照导出验收

2026-11-19 在现有隔离 PostgreSQL 176、Redis、Native pg_search 与本地 OpenViking 上验证。
应用和前端采用代码 `bf3d9205148c` 的 Linux arm64 镜像，复用已验收的私有读取器。
首次应用构建遇到虚拟机 DNS 超时。重试固定上一轮留存的 Go 与 Debian 基础镜像摘要，
使用原 Dockerfile 和缓存完成 AnyDoc/CGo 生产编译。

- 五个合成案例、三条证据、K=2。两个本地检索臂执行，随后分别确认一次本机回环回答。
  两份报告逐条保存合成支持判断。读取对照不会新增额度或模型请求。
- 正常登录后打开两份报告，从浏览器下载一个逐案 JSON。独立 Python 脚本核对每个排名、
  引用码点和人工判断，重新计算 P@K、R@K、MRR、引用支持率与覆盖率。文件标记了
  OpenViking 的一例前 K 漏检和 Native 的一例成功空排名。指定真实 PostgreSQL 回归另外
  验证未知检索状态可读回，前端回归确认该状态保留空值而非成功空排名。
- 真实 HTTP 验证另一账号及缺少一份报告返回 404，颠倒两臂、重复同一报告和混入
  人工自报答案返回 409，附加 owner 查询参数返回 422。
- 保存数据集修订 2 后，在 390px 视口下载仍得到原修订 1 的字节。页面宽度为 390px。
  删除 OpenViking 的合成观测后，Native 观测仍可独立读取，对照接口返回 404。
  旧页面点击原下载按钮时清除缓存，没有生成新文件。
- 678 项前端测试、类型检查及生产构建通过。五个受影响 Go 包的指定 race/vet
  检查通过，两项实际 PostgreSQL 回归通过。无新数据库或迁移。

[桌面对照下载](evidence/2026-11-19/evaluation-paired-comparison.png) ·
[390px 下载](evidence/2026-11-19/evaluation-paired-comparison-mobile.png) ·
[脱敏验收记录](evidence/2026-11-19/evaluation-paired-comparison-proof.json)

真实供应商与真实样本的人工质量评测仍待验收。
