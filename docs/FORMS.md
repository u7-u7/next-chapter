# 网申填写助手的支持范围

从[安装与使用说明](../browser-extension/README.md)开始。扩展更新后请重新加载。进入目标网站后，滚动到相应字段，先确认弹窗显示的域名，再粘贴资料并逐项勾选。页面跳转、表单替换或预览超过两分钟后需要重新预览。

| 招聘页面 | 识别依据 | 验证范围 |
| --- | --- | --- |
| Lever | jobs.lever.co 或 jobs.eu.lever.co 的申请路径。识别必填星号、姓名、邮箱、手机号、当前公司和个人链接 | 公开页面 HTML 的本机回放 |
| Greenhouse | job-boards.greenhouse.io、job-boards.eu.greenhouse.io 或 boards.greenhouse.io 的职位路径。支持 First Name、Last Name、Email、Phone | 公开页面 HTML 的本机回放 |
| 飞书招聘 | 企业的 jobs.feishu.cn 子域名。识别表单行标签和字段名称属性，冲突时跳过 | 本机模拟单字段行 |
| 北森 | 企业的 zhiye.com 子域名。识别单个输入框同一行未绑定的标签 | 本机模拟单字段行 |

其他 HTTPS 招聘页面仍按标准表单规则处理。已登录区域、第三方 iframe、自定义选项、文件上传、验证码及申请提交需要用户自行完成。未验证所有租户、登录后流程、Edge 或目标站点的实际保存行为。

## 代码与隐私

- [sites.js](../browser-extension/sites.js) 根据弹窗读取的网址选择规则，不申请常驻网站权限。
- [profile.js](../browser-extension/profile.js) 与网页端共用字段定义和校验。不会根据姓名推测姓氏或名字。
- [popup.js](../browser-extension/popup.js) 在确认前仅传字段定义，确认时只传勾选的值。通知网页的选项单独确认，默认关闭。
- [form.js](../browser-extension/form.js) 在隔离环境两次检查表单、字段和页面。只有在同一文档、同一节点、标签与标识一致且值仍为空时才填写。助手不点击网页按钮。网站可读取、自动保存已填写的数据。

## 回归与参考

运行 `node --import tsx --test server/test/application-form-sites.test.ts` 检查域名、姓名与主页、改动保护、预览失效和事件选择。浏览器验证使用隔离 Chromium，拦截外部请求并关闭招聘页原有脚本，在本地重放 [Lever 示例](https://jobs.lever.co/kpaonline/2e6a4c2c-b84f-4aa5-9418-9b7a3ef85b2d/apply) 与 [Greenhouse 示例](https://job-boards.greenhouse.io/westernunion/jobs/4397991009) 的页面结构。用虚构资料检查确认前为空、确认后只写入选中节点、没有点击或提交。没有向招聘方发送测试申请。

字段含义参考 [Lever 文档](https://github.com/lever/postings-api) 和 [Greenhouse 文档](https://docs.greenhouse.io/job-board.html)。国内页面结构参考 [飞书招聘测试样例](https://github.com/Xplore-LAB/qiuzhao-autofill/blob/6c160b10c71f336dc20e736419aa54716ddb2e77/test/feishu-fields-regression.cjs) 与 [北森表单适配说明代码](https://github.com/Xplore-LAB/qiuzhao-autofill/blob/6c160b10c71f336dc20e736419aa54716ddb2e77/src/beisen-zhuanzhuan-adapter.cjs)。本地识别和人工复核参考 [ResumeBridge](https://github.com/xiaocheng223/ResumeBridge)。以上仅用于核对公开结构和设计，没有引入这些项目的代码、运行时依赖或投递接口。
