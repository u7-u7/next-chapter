# 容器启动与逻辑备份恢复验收

日期：2026-11-05。状态：完整默认镜像与独立五服务已实际运行，指定注册/JWT、解析、
检索、隔离、重启和删除场景通过；后续安静离线索引恢复见独立契约，完整恢复矩阵仍未完成。80 张表内容一致
不代表私有检索、队列、删除、模型或全部部署验收通过。

## 独立环境

`docker/compose.career-full.yml` 复用原生产 app/frontend Dockerfile 和冻结私有 reader。
默认保留 AnyDoc、BrowserSkill；没有删减功能使构建变绿。数据库与 Redis 复用验收
服务定义，独立 Compose project/volume，宿主端口为 65435/6399/18082/16175。
API 与私有 reader 只共享网络 namespace，reader 监听字面回环并验证独立令牌；不暴露
reader 端口，不放开远程明文地址，不挂载 Docker socket。reader 保持非 root、只读根、
tmpfs、cap_drop 和进程/内存上限，健康探针不跟随代理或重定向。

```sh
python3 scripts/career_acceptance_env.py --container-stack --state-dir "$CAREER_STATE"
export CAREER_RUNTIME_ENV="$CAREER_STATE/runtime.env"
export CAREER_SOURCE_COMMIT="$(git rev-parse HEAD)"
export CAREER_IMAGE_TAG=acceptance
docker compose --env-file "$CAREER_RUNTIME_ENV" -f docker/compose.career-full.yml config --quiet
docker compose --env-file "$CAREER_RUNTIME_ENV" -f docker/compose.career-full.yml up -d --build --wait
```

CAREER_STATE 必须是源码之外的新私有目录。重复运行保留签名、加密和数据库身份；
不能把既有 host 验收目录作为 full-container 目录。环境文件 0600、目录 0700，不要
打印展开后的 compose 配置或把环境文件/原件/备份提交到 Git。

构建期间为小主机设置 BUILD_JOBS；只影响编译 stage，运行功能不变。迁移 CLI 固定为
与 go.mod 相同的 v4.19.1，不再安装 latest。可使用专用 BuildKit builder 的
`[worker.oci] max-parallelism=1`；[官方配置说明](https://docs.docker.com/build/buildkit/configure/)
给出此并发限制，不能因此声称镜像构建已完成。

## 已实际发现并修正的启动竞态

首次独立恢复的 pg_isready 通过了 Unix socket，但命中镜像 entrypoint 的临时初始化
服务；bootstrap 结束关闭临时服务，正在导入的 pg_restore 被 FATAL 中断。容器仍运行、
OOMKilled=false；日志明确为正常 fast shutdown，不是 OOM 或备份损坏。
相关 compose/CI 探针现使用 `-h 127.0.0.1`，只等待最终 TCP 服务。失败日志保留。
只重置了带专用 recovery 标签、没有发布端口的测试副本，原验收库未更改。

第二次导入使用最终 TCP 服务、`pg_restore --single-transaction --exit-on-error --no-owner`。
不使用 `--no-privileges`：权限语句必须恢复，不能把丢失 PUBLIC 撤销当作正常恢复。

## 一致快照与只读预检工具

`scripts/career_backup_verify.py` 只支持本机 Career 验收库。snapshot 在一个导出快照中
运行 pg_dump 与逐表指纹，保存迁移版本、扩展版本/namespace、集群身份和有效 ACL
指纹；表数据流式哈希，清单没有正文、密钥或密文。目录/文件权限、非 Git 工作树、
非 symlink、禁止覆盖及固定安全错误信息均有边界检查。
后续快照还记录源保护定义和归档/manifest 双校验清单；可修改的索引恢复工具要求同时
提供已知的两个 SHA-256，并用可信归档的临时结构重放核对目标保护，不忽略 CHECK 改写。

```sh
python3 scripts/career_backup_verify.py snapshot --env-file "$CAREER_RUNTIME_ENV" --directory "$BACKUP_DIR"
python3 scripts/career_backup_verify.py verify --directory "$BACKUP_DIR" \
  --container "$RESTORE_CONTAINER" --expected-archive-sha256 "$EXPECTED_ARCHIVE_SHA256"
```

备份包含私有原件，文件系统权限不等于备份加密。签名/加密主密钥不随数据库归档保存，
必须另行安全保管。工具要求独立集群、`weknora-career-restore-*` 容器与匹配的
`weknora.career.recovery` 标签，不执行 DROP、恢复导入或索引修复，不接触原库写入。
校验也使用一致快照；退出 0 仅是预检，应用恢复固定标为 not_verified；退出 1 是证据
不匹配，退出 2 是安全配置/操作失败。报告不覆盖旧文件，不要删失败证据换绿。

ACL 比较把 NULL 替换为对象类型的默认权限，并按角色名排序展开的有效授权；避免
“显式 owner ACL”与“默认 ACL”误报。参考 PostgreSQL 17 的
[acldefault/aclexplode](https://www.postgresql.org/docs/17/functions-info.html)。该处理仍会
检测缺失的 PUBLIC 撤销，不是忽略 ACL。

## 当前直接证据与未完成项

- 真实源库 161/dirty=false；独立 ParadeDB 0.25.11 / PostgreSQL 17.11 容器与新卷。
  同一快照归档和 80 张逻辑表的行数/内容指纹已实际取得，原件/引用数据不入控制台。
- 原归档已完整事务导入；80 表全部一致。有效 ACL 344 对象一致，迁移与扩展匹配。
  原始 ACL 13 项的 NULL/显式表示不同，经有效授权归一化证实不构成权限变化。
- **预检仍失败**：1 个 owner corpus 的 relation/index OID 与 index filenode 沿用原
  数据库身份，恢复产生的新对象不同。不能修改普通读路径使其按名字自动接管对象。
  后续安静离线恢复实现与直接应用验收见
  [VERIFIED_INDEX_RECOVERY](VERIFIED_INDEX_RECOVERY.md)；本条保留初始失败证据。
- 独立副本中做了完整 ROLLBACK 的离线实验：重映射物理身份、恢复原触发器验证、可见
  heap + REINDEX 后，正常 guard 可产生 1/1 heap ready 证明。没有提交该实验，没有
  修改原库，也没有据此声称应用检索、撤权、删除或恢复已通过。正式带可信清单验证、
  审计、忙碌状态/队列/晚到模型处理和完整隔离回归的恢复执行器仍待实现。
- full profile 未复用原验收卷；新库启动前 Career 表数为 0。默认包含 AnyDoc/
  BrowserSkill 的 app 镜像和 nginx 前端镜像均已构建并导入，linux/arm64；app image
  `sha256:72bf95a0915b233c20d7c431d45cb534007dcd0d520742339f56f78489a3d1b0`，
  frontend image `sha256:754d3672b0de135f4f3530cbc211a938e408e9651b158c6d38b304b6a68dc269`。
  五服务 app/frontend/private-reader/PostgreSQL/Redis 全部 healthy，自动迁移 161、
  dirty=false；前端 nginx HTTP 200，不是 host Vite 或 host Go API。
- 前端第一次 2 GiB V8 堆不足退出 134；恢复原 4 GiB 默认后又受到 4 GiB 虚拟机的
  物理内存限制，串行复验也确认 ResourceExhausted。失败日志均保留；专用 VM 临时
  4 GiB 交换空间后前端成功。构建完已 swapoff 并移除临时文件，恢复 Swap=0。
- 系统 Python 3.9 不支持首次脚本采用的 file_digest；已改为流式 SHA-256 并增加标准
  测试向量。当前 8 项隐私/错误/目录/环境隔离测试通过。失败归档和日志均保留。
- 两个全新 .invalid 合成账号通过原生注册/登录取得真实 JWT；匿名偏好读取 401。
  实际 multipart DOCX → Redis/native private reader → 持久解析成功，明确发布私有
  版本并检索到 Python 原文，另一租户账号读取原件与检索选择均 404。
- 生产 nginx 页面真实登录、所选来源检索、两个 Word 正文块与原文高亮已实际操作；
  [页面证据](evidence/2026-11-05/container-knowledge-reference.png) 全部为合成资料。
- 五服务完整 restart/up --wait 后，同一签名会话和原版本引用仍可读取；随后删除合成
  来源，原件/解析输出 404、旧检索选择拒绝；实际后台 pending=0、receipt=1、chunks=0。
  删除后五服务再次重启，旧原件/检索仍拒绝。五个容器的日志没有本次配置秘密、账号
  密码/JWT 或合成私文 marker。凭据和测试会话只保存在私有验收目录。
- 更多资料/同租户角色/并发与浏览器错误矩阵、迁移失败回滚、正式物理索引恢复、
  Redis/文件卷备份恢复、恢复后的模型任务不重发、主密钥关联和成本仍待实际验收。

当前镜像的业务源码基线是 `9a0dfad1d1787fa8a90109b2849e0b5dc2d55a9b`。前端来自该
提交的不可变 git archive；app 构建记录了基线与本分支 Dockerfile 覆盖的 SHA-256，
本增量未改 Go 业务代码。全部最终包装文件的不可变重建来源仍另核，不能把进行中的
缓存构建当作精确新提交的镜像证明。主目标仍覆盖原 PRD 全十模块和十五路由。
