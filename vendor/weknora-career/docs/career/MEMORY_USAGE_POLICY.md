# 原生成长记忆用途与期限

169在现有不可变记忆修订上增加可选usage_policy；不新建表/数据库，不依赖OpenViking。确认保存只表示用户接受原说法，不能证明事实、技能或模型评价正确；用途许可也不授权任何外部/模型发送。

## 确认与更新

原POST `/api/v1/career/memories/:memory_id/confirm`仍使用expected_revision、explicit_confirm、idempotency_key，可选增加：

```json
{"usage_policy":{"purposes":["interview_practice"],"use_until":"2026-11-07T00:00:00Z"}}
```

- 省略usage_policy即仅私有保存，包括迁移前已确认记录；present-null/空对象/缺字段/重复键/未知权限字段拒绝。
- 显式策略要求1–3个不重复用途：interview_practice、learning_plan、career_coaching；绝对期限未来、最多720小时。客户端RFC3339时区转换为同一UTC时刻，不改写原正文。
- 用途/期限与确认一起冻结到新snapshot；用途变化必须编辑（正文可不变）→pending→重新确认。编辑会清空旧策略，新确认不能延长旧版本或旧会话的许可。
- 模型逐次最终消息预览/同意、投影同意和query同意仍独立，不因保存策略自动发送。

Snapshot/Get/List可返回usage_policy；历史过期策略仍可本人读取。空/缺失策略在UI明确显示storage-only；默认不勾选用途。允许使用时在同一确认区选择用途/期限，不新增弹窗或隐式补选。到期后正文/历史保留，不能将使用期限当数据保留或安全擦除期限。

## 每次使用的门禁

手选面试及所有历史依赖均重新验证精确当前修订/confirmed、固定来源、策略用途和DB时钟；缺少策略、到期、编辑或用途不符拒绝新preview/confirm/send/在途/publish。已生成历史本人可读，但不能绕过失效依赖继续发送；新确认/新修订不会悄悄修复旧会话，需新会话明确选定当前版本。

模型Selected/Historical披露包含usage_policy。服务器将intent/run期限取原上限与所有native/projection期限的最小值；SQL最终转换/发布再次用DB时钟，不能靠落后host时钟续期。前端把读到的预期策略放在local-only校验map，不向selected_memories提交策略权限；实际user消息中的JSON必须逐字对应model_input。旧nil/manual结构历史兼容，新策略采用独立wire版本/指纹，策略元数据不能作为引用/能力证据。

投影Prepare/Confirm/Canonical/发送要求同purpose且projection.use_until≤native.use_until；不静默裁剪用户请求。策略失效会使projection退役并保留清理，关联query擦除。学习/辅导用途仅表示可被对应已实现消费端验证，不表示那些模型消费端已自动接通。

## 迁移与兼容

169必须停止同库旧API/worker后迁移；不改写旧snapshot、不默认授予访谈用途或无限期限。迁移将缺有效原生策略的active projection退役，保留outbox并沿167清除query。原始正文/历史不自动删除。下行拒绝已有策略事实，不通过丢弃权限或降低守卫回退。

旧无策略确认命令的幂等指纹保持默认字段名和顺序；相同旧键可恢复原回执；有策略的新请求则绑定用途/期限，同键更改冲突。Create/Edit/Confirm取DB时间维持单调，receipt-first恢复不再次确认。实际证据见[验收记录](MEMORY_USAGE_POLICY_ACCEPTANCE_2026_11_06.md)。
