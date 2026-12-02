# 原生记忆用途与期限

延续已批准十模块设计，补齐所有本地手选/历史记忆的用途和期限。复用现有确认，不加新许可表/数据库或额外确认弹窗。Snapshot/confirm支持可选usage_policy；nil和旧记录都只允许私有保存，不静默补权限。明确选择用途+绝对期限后，沿原confirm产生不可变新修订；编辑总清空策略。

用途为interview_practice/learning_plan/career_coaching，明确选择1–3个且不重复；期限未来且最多720小时。时间使用DB时钟，领域规则检查不可变确认时间的一致性，过期历史仍能本人读取。到期只是禁止上下文，不自动删除正文/备份。

手选和全部已发布历史pin均须仍为当前confirmed修订、允许该用途、来源未变且未过期。新确认不能复活旧版本的会话权限；需要重新选择到新会话。模型intent/run期限裁剪到最早native策略与projection期限，消费/发布采用DB时钟。OpenViking投影还需其独立同意，不得超越native用途/期限。

169非滚动迁移，只加规则/守卫不回填旧JSON。旧active projection缺策略即retire并保留outbox清理，query按既有retirement擦除。旧native/policy缺省字节保持，新增策略有不同模型wire指纹。旧nil确认回执的默认字段名/顺序不变；新增可选trusted字段必须omitempty。

实际验证真PG/DB短期限、旧回执、host/PG偏差、无OV配置的原生模型、浏览器默认storage-only→编辑同文→单一用途确认→手选最终消息。真实供应商质量、其他消费端、摘要/缓存清理及全产品验收继续保留。
