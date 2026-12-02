# Career API v0.11：整份提取原文规则检查

状态：实现与指定合成浏览器路径已验证；不代表完整模型诊断、真实质量或全部 PRD 验收。保留既有 v0.4 候选/审阅契约与历史，不改变其规则版本。

## 入口和权限

`POST /api/v1/career/resumes/:id/versions/:version_id/diagnosis`

这是只读计算，不生成候选集、不保存诊断、不修改原件/记忆/索引/预算，不调用模型。
复用 handler → service → `CareerStructureRepository.Basis/Get`，计算前后均检查当前活动
Web 用户、租户、精确 membership 与私有来源；同租户管理员无读取他人原件的隐式权限。
API key 不支持此入口；响应和错误沿用 Career 私有 no-store 与日志抑制。

请求最多 4096 bytes，严格拒绝重复键、未知字段、大小写别名、null 必填值与尾随 JSON：

```json
{
  "extraction_run_id": "<canonical UUID of successful owned extraction>",
  "review": {"structure_id": "<optional saved structure UUID>", "revision": 2}
}
```

review 可整体省略；出现时两字段必填，不接受 null。不接受正文、owner、引文、哈希或
客户端规则结果。run 必须对应同一简历/不可变版本的成功解析；可选审阅修订必须属于
同一来源和解析尝试。允许检查明确选定的历史修订，不覆盖或悄悄升级。

200 是实际报告；401/403 为登录/权限限制；404 不区分他人/删除/不存在或错误解析绑定；
409 为来源与所选审阅不匹配；422 为请求引用或计算容量不合约；413 为请求过大；503 为
不可安全检查的来源/协议。失败不返回空成功报告。取消不产生“已保存诊断”语义；重试重新
核对当前权限与来源。

## 报告和规则范围

完整 DTO 见 `internal/types/career_resume_diagnosis.go`：

- protocol=`career-resume-diagnosis/v1`，ruleset=`resume-evidence-checks-v1`，mode=`local_rules`。
- basis 包含既有来源版本、独立文件/文本 SHA-256、run、parser、结构/候选规则版本；review 为实际 structure/revision 或 null。
- text_runes/scanned_runes 指完整提取文本的 code point 数，不是 PDF 视觉内容覆盖率。继续扫描并统计全部提示，最多返回前 100 项，完整响应上限 1 MiB；超限明确失败。
- sections 为教育、经历或项目、技能，状态 identified/heading_only/not_identified，仅根据显式分节、字段或已选非拒绝分类，不证明资格或事实；空列表和标点不算章节内容。
- 检查四位年份标记存在性、字面 TODO/TBD/待填写等占位文本及少量笼统职责短语。可能是合法写法或项目名称，须人工决定，不自动改写或为了量化补造数据。
- 已选修订存在待审阅条目、人工陈述缺少逐字支持、位置覆盖不完整时提示。引文从不可变原文重建，不相信旧存储里的引文正文。

findings 每项包含稳定内容标识、code/category/message、可空 claim_id 与重建的 evidence。
定位为绝对 rune `[start,end)`、逐字引文/哈希与原生 locator；PDF 保留页码，DOCX 保留
正文块，不推断 Word 页码。full/partial/unknown 仅描述原文位置，不是语义准确率。
未识别内容的 document 提示没有虚构引用；无原文证据的条目仅绑定条目及来源版本。

本协议没有录用概率、能力评分、联系方式/学校/受保护属性评级或项目结果真实性判断。
它是完整文本范围的规则辅助，不能替代后续整份语义诊断与真实模型验证。

## 页面和失效

原文与证据页增加“整份原文规则检查”。没有候选集也可使用，不受候选生成 200 条目的
前置限制。选中且无草稿时包含已保存修订；有草稿时仅检查原文，并明确不含草稿。
请求单飞；原件、run、哈希、审阅修订或账号变动丢弃迟到结果。前端验证来源、总数、
每个引用的范围/逐字内容/哈希及 locator 后才允许定位。所有文本转义展示，不执行
HTML/Markdown。空结果不宣称“简历优质”或“已经核实”。

## 实际验证

- 本地域、service、handler、路由/DI 编译与相关回归通过；关键包 -race 与同范围 vet 通过。新增原生 PG/reader 集成用例已加入既有 CI 路径，本机未运行完整 verify_career.sh；下面的真实 PG 证据来自独立 API/浏览器验收，不能混称该 Go 集成套件已在本机完整通过。
- 同 CI 范围前端 461 项通过、0 跳过/失败；完整 Vue 类型检查、10 项主题检查通过；最终生产构建 25.17s 通过，保留既有大 chunk 警告。
- 真实 JWT 浏览器：合成 DOCX/PDF 上传 → 旧 Docker Redis/原生 reader → 持久结果 → 新检查 API/界面。DOCX 全文 130 字符、4 提示，Unicode 后 TBD 的 `[127,130)` 精确定位；PDF 101 字符、3 提示，TODO 的 `[67,71)` 对应第 1 页。
- DOCX 人工修改并确认一项、保存 r2 后，报告为 5 待审阅/1 确认、6 提示，正确标记需要核实的上下文支持。API 验证 r1 仍为 6 待审阅/0 确认，没有改写历史。
- 实际 API 的跨租户、错误 run、跨来源 review 均拒绝；重复只读检查前后候选集和修订数量不变。service 故障用例验证计算中删除来源的后置门禁；实际删除本次合成 PDF 后，API 返回 404，页面重新检查即清空原文、任务、引文和审阅缓存，不把清空的列表缓存伪装成空数据。
- 浏览器切换来源清除旧报告；桌面浅/深色与引用焦点已核对。请求 390px viewport 后实际仍为 1280px，已恢复默认；本次不将手机视口标为通过。

复用已有 career_acceptance 验收库，AUTO_MIGRATE=false；没有新建库、表、迁移或手工填充
解析成功行。旧 Docker 服务负责真实解析，新 API 18108/Vite 16185 读取同一已持久来源；
新本机 reader 不可用的状态如实显示，没有伪装就绪。未使用真实供应商、旧密钥或私人材料。

OCR、坏/加密/超限/超时的完整浏览器矩阵、模型语义诊断/人工质量、手机/平板与完整部署
仍须继续，不据此勾选原任务第 2 项或全目标完成。

![原文规则检查](evidence/resume-diagnosis-docx.png)
![人工审阅后的上下文证据提示](evidence/resume-diagnosis-reviewed-docx.png)
![PDF 引用定位](evidence/resume-diagnosis-pdf.png)

![来源失效后缓存清理](evidence/resume-diagnosis-source-unavailable.png)
