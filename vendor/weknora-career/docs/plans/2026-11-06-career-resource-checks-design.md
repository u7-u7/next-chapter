# 路线资源地址即时核验

实现已批准十模块设计第 6 项“核验资源链接”。旧路线资源只验证 HTTPS 格式，不访问地址；初始生成也只能复用已有链接。保留这些模型和不可变历史边界。

## 选择与范围

采用本人主动触发的单条、无持久化网络可达性检查；资源由服务端从当前保存修订定位，不接受任意待抓取 URL，也不抓正文或把结果送模型。结果包含检查时间、状态、HTTP 状态、跳转次数和最终 origin，只在本页显示。再次主动检查会再次请求，不承诺网络请求 exactly-once。

在不可变路线快照中写“verified”会使历史暗示永久有效；后台定期扫描或缓存表会增加持久任务、清理和资源开销。本次即时检查直接回答当前地址是否可达，不新增数据库、表或迁移。资源质量、相关性、课程完整性和是否需要登录仍由用户判断，不把 200 当作学习效果。

## 接口与边界

- GET `/career/roadmaps/:id/resource-check-capabilities?expected_revision=N`：本人最新路线授权后读取部署开关；默认关闭。
- POST `/career/roadmaps/:id/resource-checks`：`expected_revision`、`selection` 和 `explicit_confirm:true`。selection 为 task/task_id/resource_index 或 generation_seed/resource_index 的严格 union；没有 URL/owner/headers/body 字段。
- service 在访问前和返回前读取本人最新路线，核对身份、当前成员、来源访问、修订与所选资源。权限/删除/并发修改使结果不能返回。没有模型发送、打卡或路线写入。
- 每进程最多 8 个活跃检查，每本人同时 1 个；无排队或自动重试。当前资源检查不是分布式限流或供应商计费系统。

网络仅公开 HTTPS/443，网络总期限 8 秒，服务含前后授权最多 10 秒，最多 3 次跳转。逐跳校验 URL、凭据参数和 DNS 全部答案，固定经验证的公网 IP 连接并保持 TLS 主机名验证。沿用原生公网 IP 分类和部署 whitelist-only 限制，但管理员模型端点白名单、系统代理不能豁免公网规则。禁止 Cookie、Authorization、Referer、代理继承；不用远端响应正文/headers/原始错误当作结果或日志。

HEAD 优先，仅 405/501 用单次 Range GET 回退；收到 header 后即关闭，不读正文、不自动下载。远端可忽略 Range，因此 transport 禁止复用并限制响应头，不能把该操作称作零字节网络传输。失效、访问限制、限流、服务端错误、策略阻断、跳转超限、超时、TLS 和网络异常分别显示；超时/网络错误不等于资源不存在。

## 界面与验证

单独选择已保存资源，展示 URL 与操作影响，checkbox 初始未选，明确点击才检查。结果与模型授权分离，不覆盖原 `resource_verification:unverified`。修订、选择或身份变化清正文和同意，取消/晚到响应不覆盖新状态；结果未确认时不得自动重试。

transport 使用包内依赖注入测试公网解析/固定 IP 与真实 TLS 连接，不增加生产 localhost 开关。service 使用现有 repository Get 的真实权限链，并测试前后访问撤销/删除/修改；实际 JWT/API 再验证本人隔离。用选定公开文档执行实际网络检查，再做登录页面截图，明确公网失败/超时也保留为观测，不造成功结果。最终跑受影响 Go race/vet、前端测试/类型/构建，交付独立 Draft PR；远端 CI 的账户账单限制单独记录。
