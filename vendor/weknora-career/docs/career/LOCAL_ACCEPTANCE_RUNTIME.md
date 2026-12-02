# 本机合成验收环境

这套开发环境供真实登录、私有来源和页面流程验收使用，数据必须明确标为合成。它复用当前源码 API、Vue 前端、仓库指定的 ParadeDB/Redis，以及既有原生私有解析服务。普通 WeKnora 部署和 gRPC reader 配置不被替换。

当前验证拓扑是：API/前端在开发机运行，PostgreSQL/Redis/私有 reader 在可信 Linux 容器环境运行。它不是完整应用已通过干净 Docker 部署的证明。最新实际结果见[浏览器验收记录](BROWSER_ACCEPTANCE_2026_11_04.md)。

## 准备私有配置

需要 Go 1.26、锁文件对应的 Node 工具链、Python、Docker Engine 与 Compose。macOS 已验证 Colima 的项目专用 Linux ARM64 实例；不要把实例可运行当作应用验收完成。

```sh
python3 scripts/career_acceptance_env.py
export CAREER_STATE="${XDG_STATE_HOME:-$HOME/.local/state}/weknora-career/acceptance"
```

配置位于源码目录之外的 `runtime.env`。目录权限为 0700、文件为 0600；生成器拒绝把身份写入源码树、拒绝宽权限/不完整的已有文件，并在重复运行时保留原来的签名、加密和数据库凭据。不要把配置内容打印到终端、提交到 Git，或重新生成密钥去覆盖既有数据库身份。

所有服务只使用本次验收自己的数据库、卷和固定本机端口。默认 PostgreSQL 65433、Redis 6397、API 18080、前端 16173、私有 reader 15052；修改端口时应同步配置和前端代理。配置不包含供应商 API 密钥，也不自动开启模型生成。

## 启动基础设施与原生 reader

```sh
docker compose --env-file "$CAREER_STATE/runtime.env" -f docker/compose.career-acceptance.yml up -d --wait postgres redis
docker compose --env-file "$CAREER_STATE/runtime.env" -f docker/compose.career-acceptance.yml --profile private-parser build private-reader
docker compose --env-file "$CAREER_STATE/runtime.env" -f docker/compose.career-acceptance.yml --profile private-parser up -d private-reader
python3 scripts/verify_career_reader.py --env-file "$CAREER_STATE/runtime.env" --write-fixtures "$CAREER_STATE/fixtures"
```

独立 `docker-compose` 命令同样可用。Colima 用户应让本次命令连接项目专用 Docker socket，不必改变全局默认 context。

reader 仅监听可信 Linux 宿主的 `127.0.0.1:15052`。Colima 的本机端口转发使用它现有的认证 SSH 通道；本次已实际验证 Mac 上的回环客户端能认证访问。若部署工具未转发该端口，应配置仅绑定本机回环的认证隧道，不可通过改为公网明文绑定或跳过证书校验解决。远程生产传输仍遵守[私有协议要求](../../internal/infrastructure/careerparser/PRIVATE_SERVICE.md)中的 HTTPS、身份与网络边界。

私有镜像固定 Python/uv 镜像标识，按冻结锁文件安装完整解析依赖，不借用主机虚拟环境；构建时实际执行原生 parser 健康检查。运行身份 10001:10001，根文件系统只读、临时目录在 tmpfs，移除 capabilities，保留原生进程资源限制。该开发 profile 的 host network 不是 OS 出站隔离证明；生产还需独立网络策略验收。

探针只接收本机回环地址，从私有文件读取服务凭据，禁用代理与重定向；它验证协议版本、错误凭据拒绝、真实 PDF 文本/原生页码、真实 DOCX 文本。Word 块位置由 Go 对不可变 ZIP 独立重建，不能从原始 reader 的空块列表臆造，也不能把探针成功当作整个应用已验收。

## 启动当前源码与前端

先确认 PostgreSQL/Redis 健康，再在仓库根目录运行：

```sh
go build -p 1 -o "$CAREER_STATE/weknora-career" ./cmd/server
ENV_FILE="$CAREER_STATE/runtime.env" "$CAREER_STATE/weknora-career"
```

另一终端启动前端：

```sh
cd frontend
VITE_DEV_PROXY_TARGET=http://127.0.0.1:18080 npm run dev -- --host 127.0.0.1 --port 16173 --strictPort
```

实际浏览器入口为 `http://127.0.0.1:16173/login`。使用明显标记的合成账号和生成的 `synthetic-resume.pdf` / `synthetic-resume.docx`，不要输入真实简历或聊天中暴露过的供应商密钥。通过原生注册/登录获得真实 JWT，禁止注入用户上下文或用 mock 数据替代数据库流程。

迁移健康需检查 `schema_migrations` 的版本与 dirty 标志，而不是仅凭 `/health` 返回成功。本次已核对版本 156、dirty=false、vector 0.8.4、pg_search 0.25.11。

## 停止与验证边界

```sh
docker compose --env-file "$CAREER_STATE/runtime.env" -f docker/compose.career-acceptance.yml --profile private-parser down
```

该命令保留卷和私有身份，便于继续验证刷新与恢复。不要通过删除卷、账户或密钥来掩盖迁移/恢复问题。备份、真正删除、恢复一致性、完整容器部署、真实模型质量、OpenViking 和成本测试仍属于完整交付计划中的独立验收。
