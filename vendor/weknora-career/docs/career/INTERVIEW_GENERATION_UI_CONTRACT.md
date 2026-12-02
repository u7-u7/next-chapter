> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# 面试逐次私有发送与引用展示：UI 状态合同

2026-10-30，独立 frontend worktree `weknora-career-interview-generation-ui`，base329f113db。
此合同不创建 HTTP 路由、不启用模型、不代表功能验收。148 存储契约尚待完整冻结；API adapter 必须等 HTTP owner 确认，不猜端点。

## 状态与权限

1. Capability loading → unavailable(reason) 或 available(明确 allowed models)。未启用时不展示可执行发送按钮，不用假结果降级。
2. 用户选本次 operation（首题/追问/复盘）与模型 → fetch preview（不调用模型）→ ready。服务端随机 intent ID、session/global slot、固定 revision/next slot、exact model input、recipient provider/model/destination、expiry、previous run 和 delivery warning 均真实读取。
3. ready 默认未勾选；完整 sources+transcript JSON 文本披露。源是成功解析原文不是人工修正 claims；不匿名、不暗中截断；不含固定 system/schema 提示须明确。每次 question/followup/review 各自新披露和同意，不能一次授权整个会话。
4. explicit checkbox + confirm → confirming（固定 request key）→ known run 或 confirmationUnknown。
5. unknown confirmation 仅显式同 intent/key 恢复，不改 revision/payload/key，不自动重发。模型/来源变化使旧 preview 不可作新发送，但不得删除原未知确认恢复键；在同一 session 的安全恢复区保留 opaque key/intent/session 引用。scope 变化才全部清除。
6. 已知 run 从 scoped GET 恢复 queued/running/终态；跨 revision 的历史 run 只读可查看，不假称旧 intent 同键恢复一定成功。未知发送结果可能已执行/收费；新发送须新的 server intent、previous_run 绑定、再披露、再同意，绝不自动重投。
7. cancel 是显式本地栅栏请求，不承诺远端撤回/退款；unknown cancel 只读核对。状态未刷新不得伪进度。首次确认/恢复未知期间阻止静默离开，刷新页面丢失本地恢复键须告知。
8. 403/404 删除持久私文展示/原文引用；scope 切换清 payload、transcript、scores、sources、keys。取消旧请求+epoch 防迟响应恢复旧私文。

## 引用与主观评分

Question 引用和 Review 均是 inert 文本，禁止 HTML/Markdown 远程资源渲染。source引用按 session 固定 basis 私有接口读取的对应旧原文验证，answer 引用仅匹配真实 role=user/kind=answer；skipped 不作为证据。区间为 Unicode codepoint [start,end)，用 Array.from 精确截取，不 normalize/trim。无法取得源时显示“原文未核对”，不编造高亮或宣称引用有效。引用逐字相等只证明存在，不能证明叙述逻辑/评分真实。

Review 固定四维 relevance/reasoning/evidence_specificity/communication。assessed:0..4 且有实际回答引用；insufficient_evidence:null 且空引用。score0不是缺失，null不是0。不计算“总准确率”、录用概率或自动客观平均分；明确模型主观评价、技术正确性/资历未经验证。显示 rubric version、关联 session/run/revision 的真实服务器值，错误关联 fail closed。

## 后续验证

行为测试重点：未勾选不能发送、expiry与prop变化失效、未知保原key、同一session不能新send绕过global slot、scope late response清理、终态只读、403/404、取消未知、逐操作独立同意；引用emoji区间、伪引用/skip、0与null、四维重复缺失、inert攻击文本。浏览器/实际模型质量、公开上传和付费调用未授权。

## Source implementation (not tested) — 08:22 UTC

HTTP owner `build_generation_disclosure` and lead froze capability shape
`{available,reason,models:[{id,provider,model_name,destination}]}` and the eight
route forms documented in its HTTP contract. URL adapter now uses precisely those
fields, `approve_confirmed:true`, canonical stable request UUID, and never sends
client parent/previous/digests/recipient. Backend derives session-global sequencing.
Capabilities disabled prevents new preview/confirmation but does not hide scoped
history or same-key consumed recovery. No runtime configuration is enabled here.

The persistent panel is mounted independently of a selected-session detail so an
opaque unknown receipt survives model/source/session selection within the same
scope. Scope change unmounts/clears everything. Local scope/epoch guards do NOT
replace server atomic idempotency or source/member validation. Known prior run is
read-only across session revision changes. A successful result offers explicit
session refresh rather than overwriting a user's draft. Private references are
only fetched on a user click through existing pinned source APIs, not model calls.

New code is source-only: controller async tests, evidence/rubric tests and API/source
contract assertions are authored but no compile/tests/types/style have run. Existing
session template assertion was updated to require server capability + per-call
consent and default-unavailable panel, not the obsolete globally-never-enabled text.
