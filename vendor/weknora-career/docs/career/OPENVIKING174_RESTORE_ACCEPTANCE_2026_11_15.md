# OpenViking 0.5.3 非空容器配对恢复验收

日期：2026-11-15（Asia/Shanghai）。本轮使用真实 Linux OpenViking、PostgreSQL、Redis、Career API/private-reader/nginx 和正常账号登录浏览器；模型仅为本机认证的 16 维 SYNTHETIC HTTP 服务，真实供应商调用为 **0**。这是指定恢复与隐私生命周期证据，不是十模块完成、人工质量或真实费用验收。

## 范围和固定版本

- App/private-reader 沿用 `85dd32127254caeb59a7e8feeb5adb1f7059359c`；本轮未改后端或数据库 schema，SQL 为 174/dirty=false。
- 前端最终源码为 `727b80508b726705d6d13aeaaac9af49a45920ee`，包含 `dbc7558f215394302df1ece2e0f7cc97331c1541` 的相邻授权失效修复及后续只读授权快照通知。
- OpenViking 为官方 PyPI 0.5.3 的 manylinux ARM64 wheel，根包 SHA256 `e2a2afb8a378ef1fd4b58aacf8b994753f3c893c3252c6a7eb13285591559cbc`；Python 3.12.16、315 个实际 Python 包。可复核的原始 [Dockerfile](evidence/2026-11-15/openviking053-build/Dockerfile)、[根 requirements](evidence/2026-11-15/openviking053-build/requirements.txt)、[constraints](evidence/2026-11-15/openviking053-build/constraints.txt) 不含运行密钥。基础 Python/uv 镜像及 Python 版本固定；Debian apt 仓库未做时间快照，不承诺未来逐字重建相同 image ID。

| 服务 | 本轮本机不可变 image ID |
|---|---|
| Career app | `sha256:4c865cfcff20f2958de5c7a109fa8e276b7bf4262591202bbb1e98a25e1340d7` |
| private-reader | `sha256:7b98028369b3dbba5760b711003b7da7b45255865f49b8f8b4157a050db1bb0c` |
| 前端 | `sha256:870fb42c0820f56652e72729dc735173a1227710793a919f76cfb12d20337b4d` |
| OpenViking QA | `sha256:346b778f441fb46d4d5670c2e0946014f436586771315fb4e5c2cbf6550f93e3` |

OV 使用非 root UID 10001、只读根文件系统、独立可写 workspace 卷和只读私密配置。Career 容器 entrypoint 实际降权到 UID 1000，密钥文件需由该身份读取，0600；OV 配置属主为 10001。trusted 身份头仅由后端构建，根密钥不进入浏览器或镜像。服务与合成提供方分别在 app 网络命名空间中的字面 loopback 19130/19131，未开放公网端口。恢复保持相同 origin、deployment UUID、账号/用户散列身份，使用独立卷，源与目标不共享 writer。

## 当前 quiet 协议的真实边界

现有恢复工具要求所有 `allow_model_transmission=false`。正常 PUT 关闭该许可会由 166 的触发器退休相关投影；canonical 核验也不允许关闭后继续使用旧授权。因此，本轮没有翻 SQL 布尔值、去掉触发器或放宽 quiet 来制造 active 恢复。

本轮完成的是：**Career 投影正常退休且 cleanup verified → 保留退休历史和已消费回执 → 配对恢复包含独立合成账号非空数据的完整 OV workspace → 恢复后重新明确许可并创建全新授权代**。它不证明旧 active Career grant 连续恢复。该场景仍需要单独明确的冷恢复协议；不应把关闭发送许可改写成“旧授权仍有效”。

## 实际运行结果

1. 正规 Alice/Bob/Charlie 账号，Bob 同时具有 Alice 空间的 admin membership。Alice 手写合成记忆通过确认产生 r2，并明确 career_coaching 用途和期限；原生确认不自动投影。投影预览不调用 embedding，单独确认后真实 OV write/readback/ready；同号同键恢复同一代。Bob 自己的空间、Alice 空间管理员及 Charlie 的读取均 404。
2. 第一代投影与召回由正常浏览器逐次预览和同意，候选正文由本地 r2 重建。撤销后 ready=false、cleanup=verified；真实 `content/read` 404、`fs/stat` 404、精确 URI 的 queryless find 空集，关联 recall 404。没有把认证错误当不存在，也没有再发正文。第二代是新的明确确认，具有独立 ID；首次服务冷启动后初始化 fixture epoch 为 0，写入新增一次合成 embedding，查询再新增一次。
3. 第一版浏览器实测发现：同页投影撤销完成，召回区域仍显示旧 ready 结果。修复让相邻投影/记忆操作开始时清除授权缓存、私人结果及预览，并以 epoch/abort 栅栏拒绝迟到响应；未知发送/删除只保留原编号和确认键，不自动重新发送。再补投影只读列表读到 ready/retired/修订/接收方等授权变化时的通知。首次/相同快照及仅 cleanup 进度变化不误触发；可见投影翻页会保守清空旧召回。最终容器浏览器复验：同页撤销即结果不存在、候选 checkbox=0、失效提示出现；没有依赖手动刷新召回来掩盖问题。
4. 通过真实 OV content/write 在另一个独立 SYNTHETIC trusted 账号保存两份正文及向量，并执行真实排序检索。这些对象不冒充 Career active 授权。Career 两代均已退休/精确缺失、关联查询清除，个人许可正常关闭，旧确认重放无额外 embedding/预算。源全局 reservation 为 19，Alice 为 9。
5. 原生队列暂停且 empty；停 app/reader/UI、OV 和合成服务。OV 收到 SIGTERM 后完成关闭，实际 exit=143，与官方 bootstrap 的 `SystemExit(128+SIGTERM)` 及 Uvicorn 信号重放一致，未发生超时 SIGKILL/OOM；没有把 143 写成 0。完整关闭后再备份 workspace，包含 AGFS 正文/版本/身份注册、vectordb、系统 SQLite/队列及锁文件，未绕过进程锁。

| 配对内容 | 实际范围 |
|---|---|
| 数据库 | 191 表、15 序列、ACL v3 1939 行、SCHEMA v3 4707 定义；174/clean，quiet 全 0、其他连接 0 |
| 原生 files 卷 | 1 个文件；完整 tar 10,240 字节 |
| Redis 持久化目录 | 4 个文件，完整 multipart AOF/manifest/base/increment；tar 16,404,480 字节 |
| OV 整个 workspace | 72 个文件；tar 2,826,240 字节；配置与部署身份另以私密文件保留 |

6. 新标签网络、独立 PG/files/Redis/OV 卷导入。严格预检实际退出 **1**，原因仅为两个旧 BM25 物理身份/heap 不匹配；没有把它算通过。默认恢复 ROLLBACK 退出 0 后，全 191 表/15 序列仍与源一致；COMMIT/check-result 均 0，两个 owner 的 corpus generation 各加 1、policy generation 不变，其余 189 表（含向量、回执、授权及预算）指纹不变。OV 服务未启动前，72 个恢复文件的字节、SHA、UID/GID、权限逐一相等。
7. 默认 stock 配置、禁自动迁移首启五服务 healthy；OV 未配置且未启动。两个退休记录、原生记忆、三账号偏好/预算完整相等，旧 recall 404。随后正规配置相同逻辑 OV 部署：两份独立正文与 stat 可读，完整排序结果 JSON 与源完全相等；旧 Career 确认回放不增加 embedding 或预算，显式独立排序检索才新增一次合成 embedding。
8. 全部七服务（PG/Redis/app/reader/UI/OV/合成服务）实际停止/启动，同容器 ID、新 PID。旧退休记录、回执、独立正文保持，fixture 新 epoch 为 0，预算仍 19。之后才正常开启个人许可、获取新预览并明确确认第三代，真实 write/readback 新增 1 次 embedding/逻辑预算；正常登录恢复环境原账号，再单独预览和同意 recall，新增 1 次。旧授权未复活。
9. 模拟另一页面撤销第三代，服务端 query 404、远端精确缺失；本页未收到推送前确实仍有缓存结果。点击相邻“只读刷新投影状态”读到 retired 后，新的快照通知立即清除旧结果和可选项；未点击“刷新召回”代替此项验证。1470px 和真实 390px 视口指定路径通过，390px 的 documentWidth=390，截图已查看；不代表完整 VoiceOver/所有动态路径。
10. 再单独确认第四代，ready 后走正规 deletion-impact preview/apply，核对四代 `retire_projection` 并明确级联。当前记忆、两份历史及 revisions API 404，三类正文表相关行数 0；四代全 retired/cleanup verified、精确 Ref 缺失，关联召回为空。独立 OV 两份正文、Native 4 来源向量/2 query vector 指纹保留。全局预算为 22、Alice 为 12，删除/重放不返还或新增；最终个人发送关闭。
11. 删除后再次七服务冷重启：无复活、fixture 新 epoch chat=0/embedding=0，预算仍 22/12、quiet 全 0。冻结源另行复核全部 191 表/15 序列/ACL/schema/两个物理身份及完整 72 个 OV 文件不变，原生暂停空队列保持。目标七服务停机保卷；源恢复 stock 无 OV endpoint/keyfile、4+2 Native 向量和预算19保持，再停五服务。四个所属转发关闭、browser space 结束、构建器停止、6GiB 临时 swap 移除。原 173 五服务仍 healthy，未被替换。

## 检查与保留的失败

- 与 CI 相同的 git pathspec：45 个 Career 视图/嵌套面试/组件文件，**657 pass / 0 fail / 0 skip**。新增控制器延迟响应、未知编号保留、真实 Vue reactive 与 mounted component 回归；首个缺失失效方法的三例先失败后修复。
- 全量 `npm run type-check` 通过；10 项 theme guard 通过。最终准确 727 前端 Dockerfile 的完整 `npm run build`/镜像构建通过，chunk 警告保留。未改后端，未把以前的 Go 测试重复累计为本轮新检查。
- 第一次 stdin 构建上下文格式失败、直接 PyPI 超时、首次 OV 系统 OOM、首次前端系统 OOM 均保留原失败记录。切换可达 HTTPS 镜像后仍使用根 wheel SHA/Python 版本约束；添加所属临时 swap 后构建通过，结束已清理。不是最低资源或规模基准。
- 运行密钥、账号凭据、数据库 dump/原件/OV 归档和完整私密日志没有提交；[脱敏机器摘要](evidence/2026-11-15/openviking174-restoration-proof.json) 与构建输入可复核。

## 尚未覆盖

旧供应商密钥仍未撤销，没有安全换新/费用上限证据，未做真实 DeepSeek/百炼调用、人工相关性/引用支持性评测或真实 Native/OV 同条件质量比较。旧 active Career 授权连续冷恢复、繁忙/在途恢复、备份之后的撤销合并、多历史接收方、其他消费端及所有父级摘要/缓存清除仍待。`cleanup verified` 仅限精确 read/stat/queryless-find 的当前缺失及在途写栅栏，不是备份/WAL/下载副本或物理擦除证明。未发布 registry、未将 PR #45/#46 合并 main；远端 CI 要按最终 head 另核，不把本机通过当 Actions 通过。

![同页撤销后旧候选已清空](evidence/2026-11-15/openviking174-revoke-cleared.png)

![恢复后读到撤销状态，390px 旧结果清空](evidence/2026-11-15/openviking174-restored-refresh-mobile.png)
