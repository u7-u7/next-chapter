# 资料存储与 RAG 的运行方式

下一程的 Web 与 Node.js BFF 使用 Pi SDK 执行 AI；WeKnora Career 只提供认证、私有资料存储、解析和检索。用户模型 Key 保存在下一程的个人配置中，不交给 RAG 后端。

项目已合入 `vendor/weknora-career`，来源为原后端 main 的固定提交 `3713023d11aaae83439d2099aa9e0e2ab766063c`。来源、兼容基线及具名修改记录在 [NEXT_CHAPTER_SNAPSHOT.json](../vendor/weknora-career/NEXT_CHAPTER_SNAPSHOT.json)。运行时不再从私有仓库下载后端，也不要求 `../app` 或其他旧演示目录存在。

这是带 Career 私有接口的版本，不能未经核验就换成任意上游 WeKnora。根项目及 vendor 的许可边界、修改范围和开发协作规则见 [AGENTS.md](../AGENTS.md)；vendor 保留自己的 LICENSE、THIRD_PARTY_NOTICES 和模块身份，不自动改写其来源历史。

## 快速主路径 使用 Docker Compose

常规本地运行以根目录的 Compose 工作区为主：

```sh
python3 scripts/local.py up
python3 scripts/local.py status
```

需要更换 Web 回环端口时，使用 `python3 scripts/local.py up --port 16201`。需要停止时执行 `python3 scripts/local.py stop`，数据保留。具体前置条件、首次启动说明和岗位同步命令以根 [README.md](../README.md) 和 `python3 scripts/local.py --help` 为准。

此路径使用同仓 vendor 构建 RAG 与私有 reader，并运行 PostgreSQL、Redis、RAG、reader 和同源 Web 五个服务。安装口令与主密钥由 `scripts/local.py` 在 `.runtime/local/` 独立生成，复用同一次安装时保留；不读取开发者根 `.env` 作为共享站点的模型 Key，也不迁移旧 native 实例的数据。

`career.yaml` 是由仓库非机密模板生成的配置，不包含数据库口令、reader token 或模型 Key，可以让容器 UID 只读；运行秘密分别通过私有配置传入。生成器同时用于 Compose 与高级原生启动路径。

## 共用配置生成器

[scripts/career_config.py](../scripts/career_config.py) 只依赖 Python 标准库，导出：

```python
from pathlib import Path
from career_config import render_config

text = render_config(Path("vendor/weknora-career"))
```

函数仅读取 `SOURCE/config/config.yaml`，返回确定性的 YAML 字符串，不写文件、不读 `.env`、不访问数据库或网络。调用方负责目标路径与权限：Compose 的非机密配置可以是 `0644`，原生私有状态仍可用 `0600`。

以下八类 Career 模型流程统一生成 `enabled: false`、空模型允许列表和固定超时：编排、文字改写、模拟面试、学习路线、问答、研究 Agent、embedding 和 main 新增的整份简历诊断。其他 namespace、缩进提示词和段尾说明保留；重复的 AI 顶层 key 会明确拒绝。下一程的模型调用继续由 Pi 层负责，不借 RAG 后端的模型配置兜底。

输入应为仓库的非机密模板；如果你在外部 checkout 的 YAML 中自行加入了凭据，应按私有配置管理，不将其当作可公开读取的 Compose 模板。

## 高级路径 接入已有 RAG 与数据库

已有兼容 RAG 服务和 PostgreSQL 时，可以沿用它们，不必启动本项目的 Compose RAG，也不必运行原生初始化器。按 `.env.example` 配置 BFF：

```dotenv
RAG_BASE_URL=https://your-career-rag.example
DATABASE_URL=postgresql://USER:PASSWORD@DB_HOST:5432/EXISTING_DATABASE
APP_ENCRYPTION_KEY=YOUR_64_CHARACTER_HEX_KEY
PORT=18100
APP_ORIGIN=http://127.0.0.1:16200
```

`RAG_BASE_URL` 是不含 `/api/v1` 的服务根地址。远程 RAG 使用 HTTPS；注册、登录、个人成员关系、文档解析和私有资料检索需要与适配器兼容。BFF 按每位用户自己的后端会话访问资料，不接受通用 owner token 代替个人授权。

`DATABASE_URL` 是 BFF 的服务器数据库连接，可以复用已有 PostgreSQL 数据库，以独立 `job_assistant` schema 保存会话、个人密钥密文、批准稿和投递记录；需要相应 schema/建表权限。RAG 表与迁移由 RAG 服务自行管理。口令等 URI 组成部分中的特殊字符应正确编码。

`APP_ENCRYPTION_KEY` 可用 `openssl rand -hex 32` 单独生成，保存后保持稳定；`.env` 权限设为 `0600` 且不要提交。公开 Web 地址或映射端口变化时，`APP_ORIGIN` 也必须对应实际同源地址。

## 高级路径 原生 RAG 启动器

`scripts/start-rag.py` 用于已准备好 Go、Redis 与 Python reader 环境的开发者。它不代替 Compose 快速主路径，不安装或升级全局工具，也不会停止、重启或自动接管现有服务。

### 源码选择与本地核对

新状态默认使用 `vendor/weknora-career`。明确选择外部兼容工作树时：

```sh
python3 scripts/start-rag.py --source /absolute/path/to/career-compatible-source
# 或
WEKNORA_SOURCE=/absolute/path/to/career-compatible-source python3 scripts/start-rag.py
```

选择顺序是显式 `--source`、`WEKNORA_SOURCE`、正在复用的旧 runtime 中可核对的 migrations 源码链接，最后才是同仓 vendor。旧链接失效时要求恢复或明确指定源码，不悄悄切到新 vendor。配置/迁移链接指向另一份源码或自定义文件时拒绝混用，不覆盖旧文件。

保留的旧参数只做本地核对：

```sh
python3 scripts/start-rag.py --prepare-source-only --source vendor/weknora-career
```

它不创建或下载源码，不写 `.env`，不构建，也不启动服务。`--prepare-source` 是兼容参数：核对本地来源后继续正常原生启动；不再执行 clone、fetch、checkout、reset 或补丁写入。缺少 vendor 时应恢复完整仓库检出，而不是补填私仓凭据。

### 原生依赖

| 依赖 | 要求 |
| --- | --- |
| 启动器 | Python 3.9+，只用标准库 |
| Go | main 基线声明 Go 1.26.0；需要相应 C 编译/链接工具链，构建使用 `career_native_index` tag |
| Docker | 正在运行的 engine 和 CLI，用于独占的 ParadeDB 容器；默认当前 context，可传 `--docker-context` |
| Redis | 已安装 Redis 7+，`redis-server` 位于 PATH |
| 私有 reader | 所选源码的 docreader 虚拟环境及冻结依赖；推荐已安装 Python 3.12。也可用 `RAG_READER_PYTHON` 指定兼容环境 |

Go 按显式 `RAG_GO_BINARY`、PATH、已有的 `~/.cache/weknora-career/toolchains/go1.26.0/go/bin/go` 查找，缓存路径只是可选兼容；设置 `GOTOOLCHAIN=local`，不会自动下载 Go 工具链。Go 模块按所选源码的 go.mod/go.sum 解析。

原生 reader 默认解释器为 `SOURCE/docreader/.venv/bin/python`，保留虚拟环境的入口路径，不把符号链接解析成基础 Python。具备 uv 和受支持 Python 时，可单独在所选源码的 docreader 项目环境安装冻结依赖；这不是启动器自动执行的全局安装：

```sh
UV_PYTHON_DOWNLOADS=never uv sync \
  --project vendor/weknora-career/docreader \
  --frozen --no-dev --no-install-project \
  --python /absolute/path/to/python3.12
```

macOS 的 vendor reader 已包含具名兼容修改：只有 Linux 设置 `RLIMIT_AS`，CORE、CPU、文件大小、wall-clock 和输入/输出限制保留。内置 reader 与 RAG 默认一起启用 [v3 本地 OCR](OCR.md)。已有配置显式选用 false 时继续使用 v2。外接源码或外部服务请确认两侧 CAREER_PRIVATE_DOCREADER_OCR 一致。升级时先排空解析请求，再停旧版 reader 和 RAG 并一同重启。启动器会保留正在运行的旧进程。来源与修改摘要见 vendor 的快照清单。

启动器只识别已验证的本地 macOS reader 修订，不再修改 vendor 或用户指定的外部工作树。外部 reader 未兼容时明确停止，要求人工核对修复或接入兼容的 Linux RAG/reader；健康的外部 reader 不会被本地版本检查替换。

### 原生启动与状态保护

```sh
python3 scripts/start-rag.py
# 明确指定 Docker context 的示例
python3 scripts/start-rag.py --docker-context YOUR_CONTEXT
```

新配置使用 PostgreSQL `127.0.0.1:65442`、Redis `127.0.0.1:6402`、私有 reader `127.0.0.1:15060` 和 RAG API `127.0.0.1:18091`。这些是高级原生路径的端口，不是 Compose 的对外服务地址。

原生状态默认位于 `$XDG_STATE_HOME/next-chapter/rag`，未设置 XDG 时为 `~/.local/state/next-chapter/rag`。已有旧 `~/.local/state/weknora-career/studio-rag/runtime.env` 时继续识别该状态，不另造口令。已有 API 只有与 runtime 的进程记录及健康匹配时才复用，不以端口打开就推断属于本项目。

`runtime.env` 中的已有地址、密钥和 token 原样保留。旧配置仍指向 reader `15059` 时，不改成 `15060`、不更换 token、不重启或替换旧进程。恢复该 reader 是独立动作。

原生启动器为所选源码构建自己的 `STATE/bin/rag-service`；不依赖旧演示二进制。PostgreSQL 容器/卷、镜像、端口、runtime 归属和凭据需匹配，Redis 也要用当前状态口令通过检查。它不会删除卷、杀占用端口的进程或接管别人的同名资源。数据库迁移以实际所选源码为准，不把旧 172 与当前 main 的迁移代际混为一谈。

根 `.env` 只追加缺少的本地 RAG/数据库/加密设置，不重排、不回显、不覆盖已有模型 Key。现有外部地址与本地 runtime 不匹配时拒绝覆盖；直接接入外部 RAG 的用户不要调用本地初始化器。

只生成私有配置、不启动服务时：

```sh
python3 scripts/start-rag.py --prepare-env-only \
  --state-dir /private/path/to/native-rag-state \
  --env-file /private/path/to/application.env
```

状态目录要求 `0700`，秘密文件写为 `0600`。启动失败时检查 STATE 下私有日志；脚本不擅自清理仍健康的进程。

## 适配器与私有边界

`server/src/rag/client.ts` 使用当前用户的底层会话，依次执行保存原件、真实解析、授权来源和索引发布。只有 published 且 authorized 的来源被视为可检索；失败保留错误，不用假片段代替结果。

搜索仅接受明确选择的 policyId/generation；空选择不扩大到全部资料。命中保留来源版本、Unicode 位置和引用文本。个人简历不放进普通共享知识库，管理员身份也不自动取得另一位用户的私人资料读取权。

需要的主要后端路径均以 `/api/v1` 为前缀：

| 用途 | 路径 |
| --- | --- |
| 认证 | `POST /auth/register`、`POST /auth/login`、`GET /auth/me` |
| 资料与版本 | `/career/resumes`、`/career/jobs` 及对应 `/:id` |
| 私有解析 | `/career/resumes/:id/versions/:version_id/extractions`、`/career/extractions/:run_id` 与 `/output` |
| 授权索引 | `/career/knowledge/capabilities`、`/career/knowledge/sources` |
| [私有资料检索](SEARCH.md) | `POST /career/knowledge/search`，显式提供 `policy_id` 和 `generation`，支持关键词 `keyword`、向量 `vector` 和混合 `hybrid` 三种模式 |
| 撤权删除 | `DELETE /career/knowledge/sources/:policy_id?expected_generation=...`，随后删除自己的原件 |

## 验证范围

合仓后，在 macOS 的 Docker 引擎上从干净克隆和空数据卷启动了五个服务。通过正常 Web API 注册账号、保存岗位、上传 DOCX 并检索到各自的原文，整套服务停止并重启后仍能登录和读取资料。该次验收使用合成文件，模型请求数为零。单独同步京东来源也已完成。

维护者可在 GitHub Actions 的 [Validate 工作流](https://github.com/u7-u7/next-chapter/actions/workflows/ci.yml) 中选择 **Run workflow**，在独立 Linux 环境重跑启动与持久化验收。原生路径另已验证仓内源码识别、原有运行配置保留，以及新版后端的账号隔离和撤权后检索行为。
