# 简历模板库

用户要求参考 CodeCV 的“模板大全”，并继续实测、修复下一程功能。模板库复用当前 Vue/TypeScript、RAG 个人资料与 PDF/DOCX/Markdown 导出，不需要修改数据库。

## 来源与范围

2026-12-01 实际浏览 CodeCV 模板中心全部五页，观察到 25、25、25、25、14 条，共 114 条目录记录，保存岗位名称、标签与原站参考链接到 shared/template-catalog.ts。没有搬运缩略图、作者示例简历、使用人数或线上模板源码。

公开仓库 acmenlei/codecv 的 README 与实际 LICENSE 标示不一致；当前 src/templates/modules 只有 create，未包含线上模板大全。因此下一程独立实现并维护 10 种明确不同的原创版式，目录项提供方向参考和推荐版式，不声称逐套复刻 CodeCV 的 114 个线上设计。

## 使用流程

新增“简历模板”：关键词/标签筛选、完整目录分页、版式选择、详情预览、明确使用后编辑正文。可以主动加载个人简历或已批准内容；替换现有草稿前提示，个人正文不写入 URL 或浏览器长期存储。

原文内容和版式分开：ResumeLayout 是共享的 A4 几何、字体、颜色、标题/章节样式与间距；安全的 Markdown 文本结构由预览与后端导出共用。界面预览展示完整内容，PDF/DOCX 各自真实分页，不声称跨排版引擎逐像素一致。HTML、链接、图片和脚本均作为文字，不执行或远程读取。

选模板或导出不调用模型。模板编辑导出通过登录后的 POST /api/resume/export，传 title/content/templateId/format；不覆盖原件、不伪造批准稿记录。原批准稿导出继续兼容，并可显式指定 templateId。Markdown 保留原内容字节，版式应用于 PDF/DOCX。

## 验收

- 114 条参考记录完整、唯一且可检索；10 套原创版式参数明确不同，界面如实标识数量与来源。
- 搜索、分页、筛选、预览、使用、编辑、导入个人资料、模板切换、离页草稿保护。
- 真实 API 导出 PDF/DOCX/MD，验证中文、长文本、分页、内容完整性及样式参数应用。
- 桌面和手机页面无意外横向溢出，预览可完整滚动；字体与导出使用同源 OFL 字体。
- 旧批准稿导出与原件版本不受模板选择影响，个人资料不跨账号，非法模板与未登录请求拒绝。

参考：https://www.codecvcv.com/jianlimoban ，https://github.com/acmenlei/codecv/blob/master/LICENSE ，https://github.com/acmenlei/codecv/tree/master/src/templates/modules 。
