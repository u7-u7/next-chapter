# 在自己的域名上运行下一程

本文适用于一台主机上的 Docker Compose 和宿主机 Nginx。只有反向代理接受外部请求。Web 仍绑定回环地址，数据库、Redis、资料服务和解析器只在内部通信。个人使用保留默认设置即可。

## 1. 准备站点

- 准备独立域名、指向这台主机的 DNS、有效的 TLS 证书和续期方案。下面以 `jobs.example.com` 为例。切勿把示例域名当作自己的入口。
- 先限定验收人员可访问。应用默认允许注册，登录和注册的频率限制不能代替准入控制。内部站点应使用内网、VPN 或访问网关。开放注册前确认账号管理、数据保留与删除规则、岗位来源使用范围及故障联系人。
- 已有安装先核对版本、等待同步与解析任务完成，并按[备份与恢复指南](LOCAL_OPERATIONS.md)完成一次停机冷备和独立恢复。记录上一个可用提交和镜像。备份包含密钥与个人资料，请存放在加密磁盘。
- 建议使用专用主机和本地持久化目录，避开会自动移除本地副本的云同步目录。切勿将 `.runtime/`、备份、日志或证书私钥放进 Git 或共享文档。

## 2. 配置同一个站点地址

在包含这项功能的代码目录中运行。首次从源码构建可执行以下命令。

```sh
python3 scripts/local.py up --build --public-origin https://jobs.example.com
python3 scripts/local.py status
```

使用已验证的同版本预构建镜像时，把 `--build` 换成 `--images "ghcr.io/u7-u7/next-chapter:$(git rev-parse HEAD)"`。先确认该提交的三个镜像均已发布。命令会记住入口，后续直接运行 `up` 即可。

入口只填写 HTTPS 协议、域名和必要的端口。例如外部使用 8443 时写为 `https://jobs.example.com:8443`。不支持路径前缀、用户名、参数或片段。域名决定浏览器写入请求允许的来源，Cookie 开启 Secure、HttpOnly 和 SameSite=Strict。启用后请使用这个完整地址登录。

## 3. 接入 Nginx

将 [Nginx 示例](../deploy/nginx.conf.example) 复制到宿主机 Nginx 的 `http` 配置范围内。替换全部域名、证书链和私钥路径，并将 `proxy_pass` 的端口改成启动器打印的本机端口。如果外部端口非 443，同步修改监听端口和 HTTP 跳转目标。

```sh
nginx -t
nginx -s reload
```

只对外放行需要的入口端口。示例针对直连 Nginx 配置，登录和注册共用每个客户端地址每分钟 10 次、允许短时突发的限制。前面还有负载均衡时，先核对可信代理和客户端地址。示例关闭访问日志，避免记录私人日历链接及搜索参数。其他网关和监控也要做相同处理。

HTTPS 响应启用一年期 HSTS。先在验收域名完成测试并安排证书续期。回退应用版本时要继续为原域名提供 HTTPS，浏览器可能仍会强制使用加密连接。

## 4. 开放前验收

从宿主机检查内部依赖，并在入口所在网络检查证书和真实网页。示例中的 16200 替换为实际端口。

```sh
python3 scripts/local.py status
curl --fail --silent --show-error http://127.0.0.1:16200/ready
curl --fail --silent --show-error https://jobs.example.com/health
curl --fail --silent --show-error --head https://jobs.example.com/
python3 scripts/local.py jobs --status
```

| 验收项 | 通过条件 |
| --- | --- |
| 服务 | 五个服务均为 `running healthy`。本机 `/ready` 的 ready、database 和 materials 均为 true。公网示例对 `/ready` 返回 404。 |
| 入口 | 域名和证书一致，网页正常加载。响应包含 HSTS 和内容安全策略。浏览器能注册、退出和重新登录。 |
| 资料 | 使用合成账号上传 DOCX、PDF，核对原件和文本。保存目标岗位并检索。第二个账号看不到第一个账号的资料。 |
| 岗位 | 核对启用的来源、本次采集时间和仍在列的岗位。用“三年”和“3 年”跑一次匹配，再用更高要求确认提示年限不足。 |
| 持久化 | 重启后能打开草稿、历史版本和已保存的岗位。独立恢复后验证原件字节、历史文本和已配置连接。 |

在本机更新岗位可运行 `python3 scripts/local.py jobs --source stapply-jd`。确需完整目录时用 `--all`，会下载较大的快照。分段传输中断会在本次同步中重试；进程退出后需要重跑。来源失败时先看状态，修复网络或上游问题后只重试该来源。每日同步开关默认只涵盖四个来源，详见[岗位说明](JOBS.md)。

## 5. 监控与回退

持续检查入口证书到期时间、HTTPS 可达性、内部就绪状态、磁盘空间、备份可恢复性和岗位更新时间。出现持续 5xx、账号隔离异常、文件解析失败或资料不一致时暂停外部访问，保留故障现场，按服务检查日志并去除敏感内容。

只需撤下外部入口时，先停止代理转发，随后运行以下命令。它会复用现有数据卷和安装密钥。

```sh
python3 scripts/local.py up --local-origin
python3 scripts/local.py status
```

若要回退版本，先确认旧代码与当前数据库兼容。无法确认时，在独立目录恢复升级前的冷备与对应代码，验收后再切换流量。恢复操作默认清除公开地址、每日同步选择和远程镜像来源。保留原安装，切勿用删除数据卷的命令回滚。
