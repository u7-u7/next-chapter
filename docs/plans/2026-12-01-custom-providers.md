# 自定义服务商配置

用户要求服务商支持自定义，并以 CC Switch 为交互参考。当前固定三张官方卡片不足以承载中转、多个账号和自选模型，按“预设是模板、连接是个人记录”落地。

## 交互

左侧改为我的服务商，增加添加入口。添加分为选择预设/自定义、填写连接两步；字段为名称、API 协议、Base URL、个人 Key 与模型列表。官方模板填充地址、协议和模型，不复制旧 Key。配置可以先保存，实际使用前需填写个人 Key。

模型列表可主动读取，失败时仍可手工输入。保存不测试、不调用模型、不自动切换默认；默认服务商与模型在下方单独选择并保存。编辑时留空 Key 保持原 Key，但修改地址/协议需重新填写 Key。复制只复制非敏感配置。删除 Key 保留连接；删除自定义连接需确认，不自动回退到别人的或其他连接的 Key。

## 实现

不改数据库结构：现有 credentials(owner,provider,revision,enabled,ciphertext) 可承载每人多条连接。自定义 ID 为 custom-UUID；使用明确的版本前缀加结构化内容，加密保存定义与可选 Key。旧官方 Key 的原密文格式继续可读。停用自定义 Key 时重封装仅含定义的内容，完整删除连接保留修订墓碑。

Pi SDK 按当前用户的连接创建独立模型集合，支持 OpenAI Chat Completions、OpenAI Responses 和 Anthropic Messages。连接配置和 Key 同一修订；更新后停止仍依赖旧修订的任务。任务提交绑定页面确认过的偏好修订和连接修订，避免旧页面把资料发送给新地址。

自定义请求在独立网络边界执行 URL 校验、DNS 地址校验和固定解析地址、禁用跳转、取消与响应限额。远程默认 HTTPS；本机开发允许回环 HTTP，其他内网地址需部署方显式允许。保存本身不发网络请求。

## HTTP 增量

- POST /api/settings/providers：ProviderDefinition + clientId(UUID) + apiKey? → Provider。clientId 保持新建幂等。
- PUT /api/settings/providers/:id/config：ProviderDefinition + expectedRevision + apiKey? → Provider；仅自定义。
- DELETE /api/settings/providers/:id/config：expectedRevision → 204；仅自定义，默认选择不会自动回退。
- POST /api/settings/provider-models：baseUrl、api、apiKey?、providerId?、expectedRevision? → {models}。使用已保存 Key 时必须修订及目标匹配。
- 原 PUT/DELETE /providers/:id 密钥接口兼容自定义；原 test 可接收可选 modelId/expectedRevision。
- POST /api/ai/tasks 增加 expectedPreferencesRevision、expectedProviderRevision，由页面传递并由服务端核对。

## 验证

保留既有官方 Key 和任务回归；验证自定义增删改、两账号隔离、重复新建幂等、发现模型失败后手填、更新/删除无默认回退、真实 SDK 的三种协议请求。通过受控本机服务验证路径和鉴权，再以官方 DeepSeek 地址验证一条自定义连接；不将控制流模拟当作供应商实调。

## 参考

- [CC Switch 官网](https://ccswitch.io/zh/)
- [添加供应商](https://github.com/farion1231/cc-switch/blob/main/docs/user-manual/zh/2-providers/2.1-add.md)
- [编辑供应商](https://github.com/farion1231/cc-switch/blob/main/docs/user-manual/zh/2-providers/2.3-edit.md)
