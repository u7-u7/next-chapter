# 个人模型密钥与实际发送

日期：2026-11-05。范围：固定部署允许的标准 API Key 对话模型，以及后续 162 的
文本 embedding，账号 + 空间 + 模型独立加密配置；接通编排、面试、路线与向量发布
的冻结模型选择与实际凭据。不是供应商连通性、真实质量或费用验收。签名凭据、自动保留清理、token/金额计量和主密钥
批量重加密仍待实现；此前公开过的供应商密钥必须先在供应商处撤销并安全换新。

## 接口与权限

- `GET /api/v1/career/model-credentials` 返回 `encryption_available`、允许模型的
  `targets` 与当前个人配置的 `stored` 状态列表，不返回密钥、密文、尾号或密钥摘要。
  target 只有 model_id、revision、mode、updated_at、provider、model_name、destination，
  162 增量另加 model_type 区分 KnowledgeQA / Embedding；详情见 `API_CONTRACT_V0_7.md`。
  stored 只有前四项，移出允许列表的旧记录仍可明确停用。
- `PUT /api/v1/career/model-credentials/:model_id` 只接受完整
  `{expected_revision,mode,api_key}`，JSON 最大 8 KiB，拒绝未知/重复/null 必填字段与
  不合法 Unicode。mode 是 `personal | deployment | blocked`；personal 必须有 1–4096
  字节可见 ASCII 密钥，另外两种 api_key 必须为空。响应仅为配置状态。
- 当前活动 typed web user、租户与精确成员关系由服务端检查。请求不能指定 owner、
  目标 URL、provider、密文、加密版本或时间；管理员没有跨用户私有权限，机器 key 拒绝。
  全部响应 private/no-store，沿用 Career payload/error/panic 日志抑制和私有 SQL logger。
- 无记录是原有部署凭据模式，revision=0。任何保存准确 CAS +1；冲突 409。每个 owner
  最多 192 条记录。新密钥/明确部署回退须仍在静态允许列表且对应实际原生模型；旧记录
  即使目录移除、模型删除或加密配置失效，也可停用并清空当前密文。
- 独立启用 `career_agent` 时，研究允许列表里的对话模型可以配置个人密钥。其他用途
  仍按各自的开关和允许列表判断。设置状态和研究模型预选见[研究设置验收](RESEARCH_PERSONAL_SETTINGS_ACCEPTANCE_2026_11_19.md)。

## 保存与密码学边界

161 新建专用 `career_model_credentials`，不修改共享的原生模型凭据。
使用稳定注入的 32 字节 SYSTEM_AES_KEY、AES-256-GCM 和每次随机 nonce；版本封套
的 AAD 绑定协议、tenant、subject、model、revision。密文复制到另一账号/空间/模型或
修订不能解密。缺主密钥、长度错误、损坏或旧主密钥均拒绝读取；没有明文兼容、前缀
透传或部署密钥回退。状态读取与停用无需成功解密。

数据库保留配置修订行，避免删除重建或 A→B→A 恢复旧授权。停用/改用部署凭据会将
当前 encrypted_key 置 NULL；这不证明历史备份/WAL、供应商或其他副本已擦除。
时间沿用数据库时钟和单调已存时刻，避免应用/数据库主机偏差导致合法 CAS 被拒绝。
161 DOWN 遇到任何配置行或带凭据修订的预算事实拒绝，不静默丢失授权/预算信息。

## 实际模型与运行边界

只有 Career 的生产构造器收到 `CareerPrivateModels`，普通原生模型服务和表不改变。
解析个人凭据前重新检查 owner 成员；模型复制后才应用个人密钥，禁止修改共享实例。
新密钥的收件人必须是部署固定的 HTTPS 目标，开发仅允许精确本机回环 HTTP；拒绝
自定义模型头与签名端点；对话仍拒绝动态路由，文本向量只允许原生 hook 在预览前解析
并固定同一接收方完整 URL。用户不填写 BaseURL，也不能借此增加模型允许范围。

配置目录在缺密钥时可用一个仅供元数据解析的内部 marker 取得合法模型标签；marker
不交给生成器、客户端或网络，不表示模型可用。真实 capabilities/intent/worker 使用
真正的个人或明确部署凭据，不能以元数据成功冒充供应商连通性。

个人凭据修订通过不入库、不序列化的模型 provenance 绑定冻结 consent digest；没有
个人配置记录时保持原生历史 fingerprint 字节不变。同一明文再次保存也使旧预览失效。
三个流程的 request reservation 保存当前凭据修订，数据库插入 guard 再核对；发送后
继续/完成检查修订与 blocked 状态。更新、清除或停用会停止仍在途的本地处理及晚到
持久化，保留可能已送达的 unknown，不承诺撤回提供方数据。预算不退款。

`blocked` 明确拒绝 Career 对该模型的使用，不借部署 key 继续发送；恢复为部署模式
须再次明确保存 `deployment`。任何模式仍须独立的个人发送许可、预算、具体资料披露
和单次同意。保存或更新密钥本身不调用模型。

## 页面与验证

设置页新增独立密钥表单：密码输入、目标标签、保存/替换、停用确认/取消和明确部署
回退。远端非 HTTPS 页面禁止输入，开发回环地址例外。密钥不进 localStorage/
sessionStorage，提交开始立即清空输入，完成后清理请求引用；不回显旧值。
未知写入不保留可自动重发的密钥，也不把修订变化当成原密钥保存成功；读取最新状态
后明确继续，必要时重新输入替换。身份切换、终端拒绝、卸载均清除输入和旧状态。

本地直接证据：

- 真实 ParadeDB/native HTTP 六包最终回归：64 顶层、83 含子场景，所有层级零失败/跳过。
  45 个 native workflow 必需用例逐项匹配。首次回归有一项偏好时间 guard 失败，根因
  是 DB 比 macOS 时钟超前；已在父 PR #13 的 `87014b4eb10af2ed4ecd69c09115473729bdbe26`
  修正并以同条件复验，不隐藏首次失败。
- 仓储、service、handler、container 的 `^TestCareer`：348 顶层、597 含子场景通过，
  零失败/跳过；五个模型 snapshot/adapter/worker 包完整测试通过。HTTP 用合成 typed
  context，浏览器另外通过真实登录/JWT，不能混作同一种授权证明。
- 个人凭据 CAS 和最后一份共用额度的两个真实 PG 并发用例在 `-race` 下通过；13 个
  影响包的 native-tag vet 退出 0。161 的 SQL CHECK 明确拒绝 personal+NULL 密文，
  不把 PostgreSQL CHECK 的 unknown 当成有效配置；本地未发布的已装约束已对齐最终
  DDL，原 r3/blocked 保留，空库 UP/DOWN 与拒绝有数据 DOWN 另有实际回归。
- 新 HTTP/native 组合实测：个人 key 只出现在内存受控 HTTP 的认证头，不在消息正文或
  API 响应；三条选择器 digest 一致，同明文新修订使旧 digest 失效；同/跨租户、停用
  不回退、明确部署回退、共享原模型不变与严格 JSON 均有断言。没有真实付费请求。
  已将同一组合测试扩展为真实编排 worker：私有源件/边界 → 持久运行 → 一份预算与
  凭据修订 → 冻结原生客户端 → 受控 HTTP → 严格提案入库；重复任务仍只发送一次。
  另外验证目标被改为公网明文 HTTP 或加入自定义认证头时个人凭据被拒绝，无额外请求。
- 浏览器仅用不可认证的 SYNTHETIC 占位字符串与临时本机目标：r1 保存、刷新仍 r1；
  第二页替换为 r2，旧页提交被 409 拒绝且输入为空，读取 r2；取消停用保持 r2，确认
  停用得 r3。独立 Python AESGCM 用相同 AAD 解密实际 DB 密文，与第二页输入一致；
  r3 当前密文 NULL、原生模型 key 仍为空。API 进程更换后 r3/blocked 保持。
- 验收库 161/dirty=false、request credential guard=1；个人偏好 r3 的发送/记忆仍为
  false，reservation=0。运行日志没有配置秘密或浏览器占位 marker。临时模型允许
  配置已撤下，恢复原部署模型策略；没有把本地闭环目标当作真实供应商。
- 前端完整 424 Career 测试、10 主题、完整 type-check 与生产 build 通过；保留既有
  大 chunk 警告。本次尝试 390 视口覆盖后，实际 DOM 仍为 1280；已恢复默认，不把
  手机视图算作通过。完整响应式/键盘/无障碍与未知写入浏览器矩阵继续待验收。

命令与其范围：
`go test -p 1 -tags career_native_index -count=1 -json` 六包，
`-run '^TestCareer(Credentials|Preferences|NativeIndex|NativeKnowledge|Knowledge|IntegrationPostgresReconnect|NativePrivate|OwnerIndexNative|JobFiles)'`；
`go test -p 1 -count=1 -json` 仓储/service/handler/container，`-run '^TestCareer'`；
五包完整模型回归；前端采用现有 workflow 同样的测试、类型、主题与构建命令。

截图：[保存且输入为空](evidence/2026-11-05/credentials-saved.png)、
[并发冲突](evidence/2026-11-05/credentials-conflict.png)、
[停用](evidence/2026-11-05/credentials-blocked.png)。
独立备份、私有运行配置、认证会话、密文和主密钥均未提交；备份文件存在不表示恢复
验收已完成。远端提交与新 head CI 继续独立核对。
