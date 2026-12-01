# 私有资料存储与检索的外部依赖

下一程是独立的 Web 与 Node.js BFF 项目。WeKnora 后端是外部依赖，只负责认证、私有资料存储、文档解析和 RAG；AI 推理统一通过独立 Pi SDK 层执行。RAG 后端不接收求职助手用户的模型 Key，其 Career 改写、面试、路线、问答、Agent 和 embedding 模型调用均在本地生成的配置中关闭。

**当前适配器需要带 Career 私有 API 的后端 fork，不能直接替换为任意上游 WeKnora 版本。** 已对齐的源码是 [u7-u7/weknora-career](https://github.com/u7-u7/weknora-career)，固定基线 `db0955b4ab3518ec62641f974ad4aa9829e0ee56`。所需接口见本文末尾。完整后端源码不复制进下一程的 Git 历史；可由你单独部署，也可在被忽略的 `.runtime/weknora/` 中准备。

## 直接接入已有 RAG 服务

已经有兼容后端和 PostgreSQL 时，不需要运行本地启动器。按 `.env.example` 在项目根目录配置：

```dotenv
RAG_BASE_URL=https://your-career-rag.example
DATABASE_URL=postgresql://USER:PASSWORD@DB_HOST:5432/EXISTING_DATABASE
APP_ENCRYPTION_KEY=YOUR_64_CHARACTER_HEX_KEY
PORT=18100
APP_ORIGIN=http://127.0.0.1:16200
```

`APP_ENCRYPTION_KEY` 可通过 `openssl rand -hex 32` 单独生成，保存后保持稳定。`.env` 由 Git 忽略，文件权限设为 `0600`，不要提交真实连接信息。

`RAG_BASE_URL` 是服务根地址，不包含 `/api/v1`。远程服务使用 HTTPS；注册、登录、个人空间成员关系、私有解析和关键词检索接口必须可用。BFF 使用每位用户自己的后端登录身份，不接受一个通用 owner token 作为替代。

`DATABASE_URL` 是下一程 BFF 的服务器数据库连接，不是个人 RAG 登录凭据。可复用已有 PostgreSQL 数据库，以独立的 `job_assistant` schema 保存会话、密钥密文、任务、批准稿和投递记录；该连接需要创建这个 schema 和其表的权限。无须仅为本项目再建一个数据库。RAG 自身的表与迁移仍由外部后端管理。连接地址及口令中的特殊字符需要按 PostgreSQL URI 规则编码。

服务端配置就绪后，按主 README 启动 BFF 与 Web；浏览器只访问同源 `/api`，不直连 RAG、不持有底层 token。

## 使用本地隔离启动器

启动器适用于 macOS / Linux 开发环境；Windows 请使用具备下列依赖的 WSL 环境，当前脚本未做原生 Windows 验收。它不会全局安装、升级或自动启动 Docker、Go、Redis、Python、uv 等工具。

需要事先准备：

| 依赖 | 要求 |
| --- | --- |
| Python 启动器 | Python 3.9+，标准库即可 |
| Git | 准备外部 fork 时使用，需能访问 GitHub |
| Go 与原生编译工具 | 固定后端基线声明 Go 1.26.0；需要可用的 C 编译/链接工具链及后端要求的原生依赖。构建使用 `career_native_index` tag |
| Docker | CLI 与正在运行的 engine；能拉取 `paradedb/paradedb:v0.25.11-pg17`，宿主机架构须被该镜像支持 |
| Redis | 已安装 Redis 7+，`redis-server` 在 PATH 中 |
| 私有 reader | 后端 `docreader` 的项目虚拟环境；其声明 Python >=3.10.18，推荐使用已准备好的 Python 3.12。依赖按该 fork 的 `docreader/uv.lock` 安装 |
| 资源与网络 | Go 模块缓存首次构建和 reader 依赖可能需要下载；后端构建与数据库需要足够内存和磁盘，耗时取决于本机缓存 |

Go 查找顺序是显式 `RAG_GO_BINARY`、PATH、当前机器已有的 `~/.cache/weknora-career/toolchains/go1.26.0/go/bin/go`。缓存仅是可选兼容路径，新机器没有它时不受影响。构建设置 `GOTOOLCHAIN=local`，不会自动下载或升级 Go 工具链；Go 模块仍按外部后端的 `go.mod/go.sum` 正常解析。

### 准备源码与 reader 环境

选择已经存在的兼容源码：

```sh
export WEKNORA_SOURCE=/absolute/path/to/weknora-career
```

也可以显式下载固定基线到 `.runtime/weknora`，仅准备源码，不启动任何服务：

```sh
python3 scripts/start-rag.py --prepare-source-only
export WEKNORA_SOURCE="$PWD/.runtime/weknora"
```

该操作从指定 fork 获取固定 commit，不 reset 或切换已有 checkout；若已有目录不是固定基线，会停止并说明原因。由本启动器创建的默认托管副本会记录归属，并在 macOS 上按下节规则应用具名兼容补丁；不改用户管理的外部源码。使用 `--source` / `WEKNORA_SOURCE` 可以明确选择另一个经你单独验证的兼容 checkout；它与固定基线不同时会提示需另行核对 API 兼容。

为该外部源码准备项目虚拟环境。下面命令使用你已安装的 uv 和 Python，关闭 uv 自动下载 Python；没有这些工具时先自行准备受支持版本：

```sh
UV_PYTHON_DOWNLOADS=never uv sync \
  --project "$WEKNORA_SOURCE/docreader" \
  --frozen --no-dev --no-install-project \
  --python /absolute/path/to/python3.12
```

启动器默认使用 `SOURCE/docreader/.venv/bin/python`，也可用 `RAG_READER_PYTHON=/absolute/path/to/compatible-venv/bin/python` 指定已经安装该 reader 依赖的解释器。它执行的是所选 fork 中的 `docreader/private_service.py`，不要求旧演示项目、旧 reader 或旧二进制存在。reader 仅开放鉴权后的 PDF/DOCX 字节解析路径，不自动开启 OCR、外部 URL 或模型解析。

### macOS reader 兼容补丁

固定后端基线的 `docreader/private_service.py` 在 worker 中无条件设置 `RLIMIT_AS=2 GiB`，Darwin 会在部分 Python / 系统组合下抛出 `ValueError`，甚至无法完成 reader 健康检查。跟踪补丁 [integrations/reader-macos.patch](../integrations/reader-macos.patch) 复用已在本机验证过的 `worker_limits()` 修复：只有 Linux 设置地址空间上限；CORE、CPU、文件大小、wall-clock、输入/输出大小及解析进程限制保留。这个变化不增加 OCR、网络或模型权限。

自动处理范围严格限定为同时满足这些条件的托管副本：默认 `.runtime/weknora/` 路径、由 `--prepare-source` / `--prepare-source-only` 实际创建、存在启动器在该副本 `.git/` 中记录的来源归属，且 reader 文件精确匹配已知基线 SHA-256。macOS 上先执行 `git apply --check`，保留原文件备份到 `STATE/reader-macos.original.py`，只应用该 reader 的补丁，并核对补丁后 SHA-256。重复执行识别精确已修复版本，不再次修改。

| reader 状态 | 启动器行为 |
| --- | --- |
| 已记录的托管副本，精确原始文件 | Darwin 上应用已知小补丁；Linux 不需要修改 |
| 精确已修复文件 | 直接识别，不重新应用，也不覆写备份 |
| 用户 `--source` / `WEKNORA_SOURCE` 指定的外部原始工作树 | 不自动修改；若要在 macOS 启动本地 reader，明确提示先人工修复或改用外部 Linux reader/RAG |
| 未知内容、已有其他改动或丢失托管归属 | 不模糊匹配，不吞掉应用错误，停止并要求人工核对 |

外部源码由你管理时，可先自行查看补丁，再在所选 checkout 中检查和应用；下面命令属于你明确发起的源码修改，不会由启动器对外部树代做：

```sh
# NEXT_CHAPTER 指向下一程仓库；WEKNORA_SOURCE 指向你自己管理的后端。
git -C "$WEKNORA_SOURCE" apply --check "$NEXT_CHAPTER/integrations/reader-macos.patch"
git -C "$WEKNORA_SOURCE" apply "$NEXT_CHAPTER/integrations/reader-macos.patch"
```

如果外部 reader 源码与固定基线不同，需要先人工核对兼容性；不能强行忽略 patch 错误。也可以按本文“直接接入已有 RAG 服务”使用兼容的 Linux RAG 服务；已有 runtime 指向外部 reader 且鉴权健康时不启动本地 reader，不需要修改本地 reader 源码。

补丁来源为 [u7-u7/weknora-career 固定基线的 private_service.py](https://github.com/u7-u7/weknora-career/blob/db0955b4ab3518ec62641f974ad4aa9829e0ee56/docreader/private_service.py)，后端沿用 [Tencent WeKnora 的 MIT 许可及第三方声明](https://github.com/u7-u7/weknora-career/blob/db0955b4ab3518ec62641f974ad4aa9829e0ee56/LICENSE)，其中上游版权声明为 Copyright (C) 2026 Tencent。托管 checkout 保留其 LICENSE 和 THIRD_PARTY_NOTICES；下一程只携带此小型集成补丁，并保留来源与许可归属，具体声明见本项目第三方许可说明。

### 启动

```sh
python3 scripts/start-rag.py --source "$WEKNORA_SOURCE"
```

若已经设置 `WEKNORA_SOURCE`，也可以直接执行 `python3 scripts/start-rag.py`。已有兼容 reader 解释器时，可用 `--prepare-source` 在缺少源码时获取固定 fork 并继续启动；它不是依赖安装器，仍需满足上面的工具和 reader 环境要求。

默认使用当前用户的 Docker 配置，不写死 OrbStack。需要指定 context 时：

```sh
python3 scripts/start-rag.py --source "$WEKNORA_SOURCE" --docker-context YOUR_CONTEXT
```

启动流程为：生成或核对私有配置 → 核对已有 API 是否属于当前 runtime 且健康 → 准备选定源码 → `go build -p 2 -tags career_native_index` 生成自己的 `STATE/bin/rag-service` → 生成关闭后端 AI 的配置 → 核对/启动独占 PostgreSQL、Redis、reader 和 RAG API。

此流程不使用 `../app`，也不依赖旧 `studio/bin/career-studio` 二进制。已记录的旧 API 进程只会被识别为可继续使用的运行实例，不作为新构建输入。

| 组件 | 新配置默认值 |
| --- | --- |
| PostgreSQL | `127.0.0.1:65442`，数据库 `career_rag` |
| 容器 / 卷 | `career-assistant-rag-postgres` / `career-assistant-rag-postgres-data` |
| Redis | `127.0.0.1:6402`，独立随机口令 |
| reader | `127.0.0.1:15060`，独立随机 token |
| RAG API | `127.0.0.1:18091` |
| 私有状态 | 默认 `$XDG_STATE_HOME/next-chapter/rag`，未设置 XDG 时为 `~/.local/state/next-chapter/rag` |

PostgreSQL 仅绑定 loopback，使用独占卷，不强制 Docker `--platform`。已有容器需通过本项目标签、runtime 身份、镜像、端口、卷及数据库配置匹配检查；不匹配就拒绝操作，不接管同名容器。已有 Redis 必须用本 runtime 的口令通过鉴权检查。端口占用不会触发杀进程、删卷或强制覆盖。

初次启动会应用固定后端自身的数据库迁移（该基线至 172），并把同一个 PostgreSQL 数据库的连接交给 BFF；下一程只管理自己的 `job_assistant` schema。启动成功后的健康检查不等于已完成账号隔离、文档检索或 AI 验收。

### 既有本机环境与配置保护

若旧的 `~/.local/state/weknora-career/studio-rag/runtime.env` 已存在，默认继续识别该状态目录，避免为已运行实例另造口令。`--state-dir` 可以明确选择不同的状态目录，但固定端口与资源名称仍需独占；新目录不意味着可接管旧实例。

已有 `runtime.env` 的地址、密钥和 token 原样保留。特别是原配置仍指向 `15059` 时，启动器不会改成 `15060`、复用新 token、重启或替换旧 reader；先核对已有 reader 的鉴权健康，若它不可用则要求单独恢复该外部依赖。没有自动迁移服务或数据。状态目录中已有配置/迁移链接指向另一份源码时，也会拒绝混用或覆盖；保持原 `--source`，或在单独核对后明确安排新的 runtime。

根 `.env` 只追加缺少的 `RAG_BASE_URL`、`DATABASE_URL`、`APP_ENCRYPTION_KEY`，不会重排或回显已有模型 Key。已有 RAG/数据库地址与本地 runtime 不匹配时拒绝覆盖；如果接入外部 RAG，请直接配置 `.env`，不要调用本地初始化流程。

`runtime.env`、数据库/Redis 配置、reader token、状态日志和二进制放在私有 `STATE` 中。目录要求 `0700`，秘密文件写为 `0600`。`.runtime/`、`.env`、依赖缓存和私有日志不属于 Git 交付。

只想生成配置，不克隆、不构建、不连接 Docker或启动进程时：

```sh
python3 scripts/start-rag.py --prepare-env-only \
  --state-dir /private/path/to/rag-state \
  --env-file /private/path/to/application.env
```

`--prepare-source-only` 和 `--prepare-env-only` 各自用途独立。查看全部参数使用 `python3 scripts/start-rag.py --help`。启动失败时检查 STATE 下私有日志；本脚本不擅自清理已经启动的依赖，也不停止仍健康的进程。

## 服务端适配器

`server/src/rag/client.ts` 导出 `RagClient`，相关类型在 `types.ts`。每个实例只携带当前用户的后端会话 token。未登录拒绝读取，绝不回退站点 owner token。

```ts
const session = await new RagClient(baseUrl).login(email, password)
const rag = new RagClient(baseUrl, session.token)
const document = await rag.uploadResume(file, title, filename)
if (document.status !== 'ready' || !document.policyId || !document.generation) {
  throw new Error(document.error ?? '资料索引尚未就绪')
}
const result = await rag.search(query, [
  { policyId: document.policyId, generation: document.generation },
])
```

上传界面需明确告知“保存并建立仅个人可用的检索索引”。适配器依次保存原件、真实解析、授权来源和建立索引；只有实际 published 的来源返回 `ready`。解析或索引失败保留状态和错误，不用假片段替代结果。

搜索只接受明确选择的 policyId/generation；空选择返回空结果，不自动扩大到全部资料。命中保留来源版本、Unicode 位置、原生 basis/evidence 和精确引用文本。撤权删除先处理个人检索来源，再删除所属原件。

## 需要的后端 API

下表均以服务根目录后的 `/api/v1` 为前缀：

| 用途 | 路径 |
| --- | --- |
| 注册、登录和当前用户 | `POST /auth/register`、`POST /auth/login`、`GET /auth/me` |
| 原件与版本 | `POST/GET /career/resumes`、`POST/GET /career/jobs`、对应 `/:id` |
| 私有解析 | `POST /career/resumes/:id/versions/:version_id/extractions`，轮询 `/career/extractions/:run_id`，读取 `/output` |
| 检索能力 | `GET /career/knowledge/capabilities` |
| 授权索引 | `POST /career/knowledge/sources`，包括固定版本、简历 extraction_run_id、explicit_confirm 和 idempotency_key |
| 来源状态 | `GET /career/knowledge/sources`，published 且 authorized 才可检索 |
| 关键词查询 | `POST /career/knowledge/search`，query、top_k、selections 中的 policy_id/generation |
| 撤权删除 | `DELETE /career/knowledge/sources/:policy_id?expected_generation=...`，随后删除自己的原件与版本 |

所有私有来源接口绑定用户、租户和有效成员关系，普通共享知识库不能替代个人简历资料的访问边界。当前使用私有关键词检索；向量、混合和后端模型问答保持关闭，不能当作已接入功能。

## 已有验证与本次变更的范围

2026-12-01 在先前已配置的本机 RAG 实例中，使用真实 HTTP 和合成资料完成过这些检查：ParadeDB 的 pg_search/vector/pg_trgm 扩展、schema 172、个人关键词能力；合成 JD/DOCX 的解析和 publication；精确 Unicode 位置引用；跨账号/租户 404；撤权删除后旧 selection 拒绝。该轮未调用模型，证据位于私有运行目录，未放入 Git。

**这些记录不能证明新的启动器已在一台全新机器完成安装。** 本次可移植性修整只验证脚本语法、`--help`、临时目录生成配置、重复执行不改密钥、保留既有 15059 配置，以及配置中的关闭 AI 行为；另外在临时托管 Git 副本上检查 macOS 补丁精确应用、二次幂等、外部/未知源码拒绝，以及 Darwin / Linux 的资源限制分支（受控 resource 替身，不实际改变内核限制）。未重新拉取 fork、构建后端、安装 reader 依赖、创建 Docker 资源或重启当前服务。新的首次构建、reader 与完整资料检索流程仍需在满足前置条件的环境单独验收。
