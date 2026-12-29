# 用 AI 启动下一程

这份指南供能执行终端命令的 AI 助手和本地开发者使用。目标是在本机打开下一程，注册个人账号，保存和检索简历、岗位。代码已经在一个仓库里，包含 Web、应用 API、Career 资料后端及 PDF/DOCX 解析器。

可以把这句话交给 AI：

> 请按仓库根目录 AGENTS.md 启动下一程。检查本机依赖，运行完整服务，确认五个服务健康并给我可打开的网址。如果端口被占用，用另一个空闲端口。保留现有数据和密钥。

## 第一次启动

在 macOS、Linux 或已接入 Docker Desktop 的 WSL 2 中打开终端。需要 Git、Python 3.9+ 和带 Compose 的本地 Docker Engine。首次构建会从公开的镜像仓库、npm、Go 模块代理和 Python 软件包索引下载依赖，建议为镜像和编译缓存预留约 30 GB 可用磁盘。后续启动会复用本机镜像与构建缓存。

```sh
git clone https://github.com/u7-u7/next-chapter.git
cd next-chapter
python3 --version
docker info --format '{{.ServerVersion}}'
docker compose version
python3 scripts/local.py up
```

已经在克隆目录里时，从依赖检查开始。Docker Desktop 用户先等引擎启动完成。缺少容器引擎时按 [Docker 官方安装说明](https://docs.docker.com/get-started/get-docker/) 准备 Docker 与支持 `up --wait` 的 Compose。这个路径在容器中构建 Node、Go 和 Python reader，主机无需另装这些应用依赖。第一次启动的时间取决于镜像下载和 Go 编译，请让命令运行到健康检查结束。

## 怎样算启动成功

```sh
python3 scripts/local.py status
```

应看到 `postgres`、`redis`、`rag`、`reader`、`web` 均为 `running healthy`，并打印 Web 地址。首次安装从 [http://127.0.0.1:16200](http://127.0.0.1:16200) 起选择空闲端口。使用命令打印的同一地址进入页面，这也用于校验登录及保存请求的来源。

在页面选择「创建账号」，注册本机工作区。可在「目标岗位」保存一份岗位描述并检索其中的词，或在「我的简历」上传 PDF 或 DOCX。扫描版 PDF 可在本机按页识别，保存前请对照原件核对数字和姓名，详见[扫描件 OCR 说明](docs/OCR.md)。登录、存储和检索在本机运行。需要使用 AI 改写或面试时，由每位用户在「API Key 设置」中连接自己的模型。

新安装有独立的空数据库。想试用「岗位大全」时，可以先同步一个较小的公开来源：

```sh
python3 scripts/local.py jobs --source stapply-jd
python3 scripts/local.py jobs --status
```

命令报告来源同步完成后，在页面刷新目录。用 `python3 scripts/local.py jobs --list-sources` 查看全部来源。需要导入整个目录时再使用 `--all`，它会下载更大的数据文件。

## 日常使用

| 需要做什么 | 在克隆根目录执行 |
| --- | --- |
| 启动或更新本地服务 | `python3 scripts/local.py up` |
| 换一个 Web 端口，例如默认端口已占用时 | `python3 scripts/local.py up --port 16210` |
| 查看服务和网页健康状态 | `python3 scripts/local.py status` |
| 查看失败服务的近期日志 | `python3 scripts/local.py logs rag`（也可填 web、reader、postgres、redis） |
| 开启或关闭每日岗位同步（记住选择） | `python3 scripts/local.py up --daily-jobs` 或 `python3 scripts/local.py up --no-daily-jobs` |
| 每日同步所有已登记的公开来源（下载量较大） | `python3 scripts/local.py up --daily-jobs-all` |
| 使用已发布的当前提交镜像 | `python3 scripts/local.py up --images "ghcr.io/u7-u7/next-chapter:$(git rev-parse HEAD)"` |
| 切回本地源码构建 | `python3 scripts/local.py up --build` |
| 停止并保留数据 | `python3 scripts/local.py stop` |
| 停机后冷备到仓库外的新目录 | `python3 scripts/local.py backup /Volumes/Backup/chapter` |
| 在未初始化的新克隆恢复，随后执行 `up` | `python3 scripts/local.py restore /Volumes/Backup/chapter --port 16210` |

启动器会记住端口。需要明确指定端口时使用 `up --port`。若构建阶段下载失败，先检查报错对应的公开镜像或软件包索引能否访问，再重跑 `up`。如果五个服务里只有一个不健康，先看该服务的日志。

若下载 Go 模块失败，可通过 `NEXT_CHAPTER_GO_PROXY` 为本次源码构建指定可信的 Go 模块代理，默认值为 `https://proxy.golang.org,direct`。

如果卡在解析器的 Python 依赖下载，可以切到中国科学技术大学 PyPI 镜像。启动器会记住选择，下次直接执行 `up` 即可。镜像提供同一版本的文件，安装时仍按仓内锁文件校验摘要。

```sh
python3 scripts/local.py up --python-mirror ustc
```

安装配置位于克隆内的 `.runtime/local/`。其中 `stack.env` 包含数据库口令、安装标识和个人 Key 的加密主密钥，启动器会在重复运行时复用它。请按[完整备份与恢复指南](docs/LOCAL_OPERATIONS.md)停机备份四个数据卷和安装配置。备份含所有账号的数据和明文密钥，请使用加密磁盘。AI 排查时使用 `status` 和单服务 `logs`，避免把配置文件、展开后的 Compose 配置或用户 API Key 粘贴到聊天或 issue。

宿主机进行前后端热更新，或接入已有兼容后端时，见[开发环境说明](docs/RAG_SETUP.md)。
