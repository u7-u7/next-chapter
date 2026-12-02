# 五服务172：2a干净安装与7a准确重建升级

日期：2026-11-14。先记录准确 `2a780ef794bc74417ea3f0ec200ae769f1127b71` 的干净安装，再记录下方 `7a02ca48605516c3126333a9e854e0c28cc97d40` 的准确重建及保卷升级。后者包含 [安全覆盖 v3](RECOVERY_SECURITY_SCOPE_V3_2026_11_14.md)。这些结果不是全部 Career、真实模型或最终部署完成的声明。

## 构建与镜像

三个上下文均来自该提交的不可变 Git 归档，无主机源码或私有配置覆盖。默认 AnyDoc 和 BrowserSkill 均保留。Cargo/Rustup/APT 使用记录过的 HTTPS 构建源，保留校验，不通过降低 Go 版本或关闭 CGo 规避链接问题。

| 镜像 | 实际镜像 ID |
|---|---|
| app | `sha256:fe70f2289796118a6b041e109cee23e4a9d935593879ad15e92c87d2e0c0759f` |
| UI | `sha256:7eab1f835e809b61b271b82a21ac0d0f7d8adfc6d50624cb1bebc5e55372f538` |
| private-reader | `sha256:194068679a618b78dfaa2ef8ccce1ad9fdff6f39bb29905c23b975ccea6e408b` |

reader 从 04:30:50 UTC 至 05:51:17 UTC 持续完成锁定依赖安装，终态退出 0；没有因为等待超时另开一份构建。应用实际二进制的 build info 为 Go 1.26.11、linux/arm64、CGO_ENABLED=1、tags=anydoc；认证 system/info 返回同一完整提交和 Go 版本。UI 编译资产包含既有 Vite 规则产生的七位显示提交 `2a780ef`，不以后端版本代替前端证明。

断网、只读、UID1000 的镜像检查通过：BRS `bsk 0.3.1` 可执行，扩展 ZIP manifest 为 0.3.1，BRS LICENSE、8 个声明许可文件存在，两个源码 ZIP 哈希匹配。DuckDB spatial/excel 预装文件可读；本页尚不据此声称独立查询已验证扩展 LOAD。

## 五服务启动与权限

使用新建的专属 VM/Compose 项目和全新命名卷，原项目服务未停改。ParadeDB 与 Redis 公共基础镜像从现有本地缓存复制，ID 逐一核对相同，没有复制任何数据卷。私有环境只含新生成的验收凭据，不配置模型或 Langfuse key。

构建期间另行临时停止的十个旧验收容器已按原状态和依赖顺序恢复，均运行且有健康检查者均 healthy；原卷、镜像和配置保留。这里“未停改”指既有作为源基线的五服务，不隐藏旧验收资源的临时停用。

postgres、redis、app、private-reader、frontend 五个服务均实际 healthy，Compose wait 退出0。另直接 SQL 验证 `172/dirty=false`、pg_search 0.25.11，初始 models=0，未出现173诊断表；不把 `/health` 当迁移成功证明。认证 system/info 的 db_migration_failed=false。

app 实际服务进程 UID1000。reader UID10001、read-only、全部 capabilities 去除、pids=128、128MiB noexec tmpfs，确认只共享 app 的网络命名空间。API 的专属认证解析能力 ready=true、parser=career-private-docreader/v2。AnyDoc 引擎 available=true；本五服务 profile 不运行普通 gRPC DocReader，云端解析也未配置，不把专属私有 reader 冒充普通 reader。

本轮增加了私有 internal 网络覆盖。实际 Docker 未发布主机端口，入口因此采用现有 SSH ControlMaster 直接转发 VM 内可达的容器私网地址，保留 internal 网络；没有重启服务、开放外网端口或修改其他转发。该配置差异不隐藏为默认 Compose 的发布端口已经可用。

## 正规登录与真实 DOCX/私有检索链

通过新 frontend nginx 的真实代理，正规注册/登录合成账号取得 JWT。DOCX multipart 上传201，正式 extraction202，经实际 Redis worker 与该 private-reader 成功，保存70字符原文及两个 DOCX 正文块。

随后通过正规 API 明确发布该来源到本人 Career 私有关键词索引，状态 active/published；选定 policy/generation 后查询 `Python` 命中一条。引文字面等于提取原文对应 rune 范围，quote SHA、不可变来源版本/原件 hash 和两个 DOCX block locator 均核对。没有伪造 Word 页码，也没有复制到普通共享知识库。

个人发送许可始终关闭，reserved_requests 始终0；关键词能力可用，vector/hybrid/QA未配置。本轮不调用真实供应商，不把一个合成命中当真实检索质量。五个服务 stdout+stderr 的完整启动日志均检查过新生成的运行秘密未出现。

## 实际浏览器引用路径

在上述 nginx 页面正常输入合成账号凭据登录，没有注入前端身份或替换 API。选择已发布来源、输入 Python、点击检索，再打开“核对来源与原文定位”；实际高亮完整 `[0,70)` 字面原文，并显示两个 DOCX 正文块。原件上传和解析在前述正规 API 上完成，不冒称本轮浏览器也重新上传过。

桌面1470px、手机390×844视口均无横向溢出；Tab 从引用按钮到“关闭原文”，实际显示3px焦点轮廓。截图已查看：[桌面](evidence/2026-11-14/clean-container-keyword-desktop.png)、[手机](evidence/2026-11-14/clean-container-keyword-mobile.png)。这是该引用路径的浏览器证据，不是十五路由或完整无障碍验收。

## v3修复后7a准确镜像与保卷重启

在保存上述证据后，仅停止新验收项目的五服务，保留原命名卷和全部运行秘密。对准确 `7a02ca486` 再生成不可变 Git 归档，重新构建三个默认功能镜像；app/UI/reader 分别于06:52:44、06:58:02、06:58:10 UTC退出0，Rust/依赖缓存复用，没有重启最初那份已完成构建。

| 7a镜像 | 实际镜像 ID |
|---|---|
| app | `sha256:76d83f7d79b3243380c4e7dc4e28bd1d8c11c4437dfc89e935dd018ac3ad7fb5` |
| UI | `sha256:442ff15260d87d770efdf31c7f49e6c45987eea2fe0788fb80c95fe2d8e50fbb` |
| private-reader | `sha256:1d90e90f9414a02598434db40f5eb587c5bde1564f15c30a058706c407591f91` |

更新镜像 tag 后 Compose wait再次退出0、五服务healthy，postgres/redis/files三个卷名称与升级前相同。原JWT无需重新登录即可重读：关键词完整JSON、提取完整JSON、原DOCX字节SHA均与升级前一致；发送许可仍false、预算仍0。后端实际提交为完整7a、Go1.26.11、DB172、db_migration_failed=false；AnyDoc可用、专属reader就绪、BRS仍0.3.1，前端编译资产为显示提交7a02ca4。

实际镜像里的 `/app/scripts/career_backup_verify.py` 字节SHA与7a源码完全一致，加载得到 ACL/schema两个v3覆盖、MAX_MIGRATION=172，确认修复已打入镜像。此处是保卷停止/启动与升级后的API重读，不代替独立目标备份恢复、在途Redis故障或新版完整浏览器复验；上方截图明确属于2a页面。后续仅补记本文档的提交不改变上述准确镜像来源。

## 非空v3独立目标后续

该源随后生成包含一份非空owner corpus的v3快照，在独立目标完成正常身份拒绝、显式重建和7a五服务读取/撤销/删除/重启检查；原源在冻结窗口全部182表/15序列/ACL/结构未变，验证后已恢复运行。详见 [非空172/v3恢复证据](NONEMPTY_172_V3_RESTORE_ACCEPTANCE_2026_11_14.md)。这仍是单份合成关键词来源，不扩展为全部业务、旧Redis或非空文件卷已恢复。

## 仍需继续

这组镜像的其他浏览器交互、在途应用/reader/Redis/数据库故障、非空文件卷、独立备份目标恢复和并发矩阵继续验收。173完整容器仍须准确提交构建与验证。真实 DeepSeek/百炼与人工质量分仍未验收，不能以本页勾选十模块最终目标。
