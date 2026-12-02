# 最新 172 容器与恢复验收进展

日期：2026-11-13。完整十项目标仍未完成。本页记录本轮实际执行结果，不把离线数据库恢复替代完整应用、浏览器、供应商或质量验收。

2026-11-14 更新：准确 `2a780ef79` 的三个镜像已成功构建，独立五服务 healthy、SQL172/dirty=false、nginx 注册登录、真实 DOCX/Redis/私有 reader 及原生关键词链已通过指定路径，见 [干净五服务初验](CLEAN_CONTAINER_172_ACCEPTANCE_2026_11_14.md)。下述 v2 离线恢复是当时版本的历史证据，未涵盖后来发现的列授权/RLS 缺口；新 v3 覆盖与重新快照要求见 [安全范围修正](RECOVERY_SECURITY_SCOPE_V3_2026_11_14.md)。

## 代码与不可变构建

- 重新核对远端 main 为 `6657e44e4fe6b0057d060405692da3c6e34c9707`，包含此前 #4–#44 的合并及原生索引单调时钟修复。
- 在隔离分支 `feat/career-container-recovery-current` 中三方合入此前本地 `db0955b4ab3518ec62641f974ad4aa9829e0ee56` 的完整逻辑恢复工作，无冲突，未覆盖 main 的后续修复。原工作区的 Dockerfile 修改及未跟踪 get_jobs 文档保留。
- `19c28158355ed45350c8dd58f5a6448b17cda3f0` 增加 Cargo registry/git/架构 target 缓存及临时 BuildKit source-config secret；未提供 secret 时仍用官方源。配置不 COPY 进镜像，不通过 ARG 传递。未提供编译器版本参数时记录实际 `go env GOVERSION`。
- 该提交首次实际构建在 BrowserSkill 全历史克隆时发生 GnuTLS/early EOF，退出 128；不是成功镜像，失败日志保留。
- `7eed368104cd8c29e77dd54ce8ae34035e03f014` 改为仅获取已固定的完整 SHA、分离检出并校验 HEAD。HTTP/1.1 仅作用于该次 fetch，TLS、扩展/daemon 同提交、pnpm frozen 与 Cargo locked 均保留。Host 实际 fetch 7.34 秒，历史 1 个提交，HEAD 与固定值一致；Docker 内 BrowserSkill 扩展和 daemon 实际构建成功（590.9 秒）。完整 app 随后因官方 HTTP Debian 软件包下载超时退出 100，不能当作成功镜像。
- 11 月 14 日继续修正 HTTPS/镜像源的 CA 引导：从纯官方 Go base 复制可信 bundle，保留正常 CA 包安装、TLS 和 GPG 校验。实际探针发现 `COPY --chmod=0644` 同时把新建父目录设为 0644，导致 `_apt` 无法读取；修正公开证书目录为 0755、bundle 保持 0644，并为首次 APT 指定 CAInfo。小型真实 Node 构建中 HTTPS 更新、正常 CA 包安装及安装后默认信任更新全部通过（3.2 秒）。失败探针保留，没有关闭证书验证。
- 每次重建均使用相应精确提交的不可变 git archive，没有工作区覆盖；保留默认 AnyDoc、BrowserSkill 和安全 reader。该阶段三镜像与五服务尚未通过；11月14日终态另见上方更新，完整应用恢复仍未完成。

## 工具与当前源库

整合工作区执行以下必要检查通过：

```sh
python3 -m unittest discover -s scripts -p test_career_backup_verify.py -v
bash -n scripts/build_browserskill.sh scripts/build-anydoc-lib.sh
bash scripts/check-license-bundle.sh
git diff --check
```

备份/恢复工具标准库测试为 31 项；它们不代替下述真实 PostgreSQL 检查。

本轮只读确认现有源库为 172、dirty=false；所有版本适配的在途/有效发送许可/待处理清理计数均为 0，live OpenViking projection 和未验证退休投影均为 0。源 API 在备份和离线验证窗口未启动，快照前没有其他数据库客户端。未调用供应商或重新授权外部投影。

## 本轮真实离线恢复

重新建立 v2 一致快照及归档、manifest 双 SHA-256，不复用上周已经结束冻结窗口的旧归档。归档及凭据、审计和私有诊断只留在 Git 之外的私有验收目录，不发布原件或密钥。

| 检查 | 本轮实际结果 |
|---|---|
| 新快照范围 | 182 张 public/career_private 非扩展应用表、15 个序列状态、1101 个有效 ACL 对象、4195 个结构定义；172/dirty=false |
| 独立恢复目标 | 新专属容器/卷及 internal 网络，没有发布数据库端口；等待最终 TCP 就绪，从 template0 初始化；事务导入成功，保留 ACL 语句 |
| 原物理身份拒绝 | 182 表内容、ACL、结构、序列、迁移和扩展匹配，但旧 owner-index OID/file 身份不匹配，严格预检按预期退出 1；未放宽正常读取 |
| 视图负例 | 在事务内改变 171 的 `career_memory_context_edges` 定义，结构保护拒绝；完整回滚 |
| 触发器负例 | 在事务内停用 `career_native_index_corpus_guard`，结构保护拒绝；完整回滚 |
| 序列负例 | 在事务内用可回滚的 ALTER SEQUENCE RESTART 改变状态，序列保护拒绝；回滚后全部 15 序列指纹仍与快照一致 |
| 离线 ROLLBACK | 实际重绑定并重建后回滚，退出 0；随后重新核对全部 182 表及 15 序列与原归档一致 |
| 离线 COMMIT | 使用可信归档/manifest、原保护条件、无其他客户端及 quiet 状态执行，退出 0 |
| 提交结果复核 | `--check-result` 核对 prepared/committed 审计及目标事实，退出 0；不靠重复执行 COMMIT 判断未知结果 |
| 源库保留 | 恢复完成后以新一致读快照再次核对源库：全部 182 表、15 序列、结构、ACL、迁移和扩展仍与本轮备份一致 |

上述结果的应用恢复状态仍为 `not_verified`。独立恢复目标与归档保留以继续应用层验证，没有覆盖原库。

## 仍需继续

1. 三镜像与五服务的指定初验已有新记录；继续 v3 修复后准确镜像重建、完整浏览器/重启/恢复及173独立容器验收。
2. 最新恢复应用的签名/AES 身份、Redis 实际持久化与文件卷恢复，以及原件、审阅、匹配、导出、面试/路线/投递/记忆/评测历史、Native 检索、隔离、重启和副本删除验收。
3. 繁忙状态、备份后新增/删除事实合并等完整恢复边界，不能用本次安静窗口替代。
4. 用户确认旧供应商密钥尚未撤销，因此继续关闭真实 DeepSeek/百炼调用；轮换、安全输入及费用上限仍待具备。
5. 人工标注真实质量、完整真实模型和十五路由最终验收继续保持未完成。

源 Redis 另核：原 host Redis 8.10.3 的 6415 端口无 listener/对应进程，现有独立 63799 服务不复用。只找到 11 月 6 日的 standalone RDB（离线校验成功，含 DB13），不能冒充本轮源队列快照或 AOF。当前源本地文件目录实际为空，已私有归档且归档前后未变；这不证明非空文件卷恢复。实际 Career 队列和文件卷验收仍需继续。

11 月 14 日独立合成 Redis 持久化检查已实际通过：新建 source/target、Redis 8.10.3、network-none、无端口、appendonly=yes/appendfsync=always。完整归档 multipart AOF 的 base、增量及 manifest，源文件哈希、归档成员及恢复启动前文件哈希一致；string/list/hash/zset/stream 与绝对 PEXPIRETIME 对照一致，base 之后删除的 canary 未复活。恢复后已确认写入再执行 SIGKILL，退出 137 且非 OOM；重启后值、类型、stream、绝对到期和删除状态一致。专属容器、卷及远端私有配置均已清理并独立核对不存在。首次 INFO 解析和新版 manifest offset 字段不兼容的辅助脚本失败保留，按真实 Redis 8.10.3 格式修正后再实测通过；未减少断言。**这是合成 Redis 持久化检查，不是旧源 Redis 恢复或 Career 业务队列端到端通过。**

正式 [PR #45](https://github.com/u7-u7/weknora-career/pull/45) 已建立，非草稿。本轮完整容器构建源为 `dda3f751cc1378e1a58d90a75ac600261de6e191` 的不可变归档，已越过 HTTPS/APT 失败点，继续实际构建；不可提前认定镜像成功。准确提交的 [backend CI 43464049009](https://github.com/u7-u7/weknora-career/actions/runs/43464049009) 没有启动任何步骤，GitHub 注明账户付款失败或额度需提高；本地通过与远端 CI 不混淆，没有修改账单或分支保护设置。

整份简历模型诊断也已重新审计：现有规则检查、原文定位与人工审阅可复用，但独立模型诊断及持久报告仍缺实现；不能仅补一次真实模型调用就将该项勾选完成。
