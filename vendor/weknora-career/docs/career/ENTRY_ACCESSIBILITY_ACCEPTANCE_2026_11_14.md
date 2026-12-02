# 登录标签与十五路由入口可访问性

日期：2026-11-14。使用明确合成账号、正式前端构建预览及未改的b987/173容器API；不是十五模块完整业务、全部WCAG或真实模型质量验收。

## 登录与注册标签修复

浏览器实际DOM确认：此前登录两个、注册四个输入框没有ID，也没有关联的可见label。Chrome可访问树使用placeholder作为名称，因此不能笼统称为完全无名，但可见字段名称没有正式关联。

提交`ec37414e6`保留TDesign输入/校验/提交逻辑，给六个FormItem指定for，并用本页小型directive将稳定ID赋给组件内的原生input。原因是当前TDesign把普通attrs应用到wrapper，直接给组件写id不能完成原生label关联。无需额外隐藏标签或改写输入组件。

实际浏览器复验：DOM每个输入恰有一个关联label，可访问树名称为邮箱/密码，以及用户名/邮箱/密码/确认密码（含原有必填标记），来源为原生labelfor，placeholder被覆盖。点击可见标签确实聚焦对应输入；真实Tab依次经过登录两个、注册四个字段。390px无页面横向溢出。正常填写本轮合成账号并成功登录；注册只验证字段及键盘，没有提交新账号。见[手机注册字段](evidence/2026-11-14/auth-labelled-registration-mobile.png)。

Node24.22.2运行现有`Login.mobile.test.mjs`、`registrationPolicy.test.ts`共7项，零失败/跳过；完整`npm run build-with-types`通过，Vite25.89秒，保留既有大chunk警告。构建标签仍为提交前2f9，实际Login.vue SHA已与ec374提交核对；不冒称现有Docker UI已包含后续修复。

## 90个真实入口状态

按PRD十五条实际路由，在1200、768、390三种宽度及light/dark两主题逐一导航，共90个唯一组合。使用当前合成账号的已保存简历/投递资料；JD、面试、路线、记忆、评测等主要是空列表或默认关闭的入口。没有为页面注入身份、替换API或填充假成功。

| 检查 | 指定范围实际结果 |
|---|---|
| 路由/主题 | 15路由×3宽度×2主题均有实际h1/main，theme-mode与目标相符 |
| 宽度 | 各页面scrollWidth等于所测innerWidth；不禁止表格/看板在自身容器内滚动 |
| 控件名称 | 当时可访问树中的非ignored textbox/combobox/checkbox/spinbutton/button/link/tab/radio未出现空名；不包括未打开的动态表单或非语义点击元素 |
| 当前导航 | 每次恰一条Career导航有aria-current=page |
| 跳转链接 | 每次先程序聚焦“跳到主要内容”，再按真实Enter，main取得焦点且轮廓3px；不是声称遍历了每个控件的Tab顺序 |
| 页面告警 | 本例入口没有role=alert内容；不据此推断所有错误路径已验证 |

逐项机器记录见[90状态矩阵](evidence/2026-11-14/entry-accessibility-matrix.json)，没有把重复控件跨状态求和冒充独立覆盖量。

另在前台页面用真实首个Tab进入可见skip link，再按Enter聚焦main。手机导航展开后，主内容inert，实际可访问树不再暴露main；Escape关闭后焦点返回导航按钮。再次用Enter展开、Tab到档案链接并Enter导航，菜单关闭，焦点进入新页面main。见[手机深色导航](evidence/2026-11-14/entry-mobile-dark-navigation.png)、[平板浅色设置](evidence/2026-11-14/entry-tablet-light-settings.png)。这几张图已逐一查看，不代表所有90状态都做过完整人工视觉审查。

## 失败观察与边界

首次networkidle等待因前一路由请求仍被计为在途而超时；核对当前DOM已完成、原生health200后，改按页面任务状态核对入口，不把该等待当成通过或全部后台请求结束证明。首个Tab在未前台聚焦的页面没有进入网页；明确Page.bringToFront后复验通过。标签脚本起初只接受CDP的label枚举，实际是labelfor，按实际协议修正，不改产品来迎合断言。

临时预览16685停止、浏览器空间关闭；个人发送许可保持关闭，预算仍10，fixture第三epoch仍3请求，未新增模型调用。实际VoiceOver音频、全部文字对比度、验证错误关联、密码显隐控件、动态抽屉/长数据及完整业务/身份切换键盘矩阵仍待验收。不得据此勾选完整清单第10项完成。

## 备份范围核对

另一次只读源码审计确认，Career原件内容在`career_source_blobs.content BYTEA`，见[原件存储](../../internal/application/repository/career_documents.go)和[类型](../../internal/types/career_documents.go)。先前173独立恢复后原DOCX SHA相等，已经证明非空Career原件恢复；不能仅因原生files卷为空就撤销此证据。

剩余卷边界是普通WeKnora的`/data/files`及Redis真实持久化目录，现有逻辑dump工具没有打包这两项，配对恢复仍待完成。已批准恢复设计明确不复制旧active模型队列当新授权；quiet拒绝有效同意、queued/leased/sending是正确约束，不应把“必须自动重放已发模型请求”另加成原始任务的完成门槛。后续应验证非空原生文件下载和暂停合成队列的配对恢复，不放宽发送门禁。

后续同日已完成上述指定安静配对恢复，见[独立增量](PAIRED_NATIVE_RESTORE_ACCEPTANCE_2026_11_14.md)；本页原检查窗口和完整忙碌恢复边界不倒改。
