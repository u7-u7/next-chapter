# 简历扫描件和异常编码 PDF

在「我的简历」上传 PDF 即可。解析完成后，对照原件检查姓名、日期、电话号码和项目数字。发现误识别时，可以校对后保存新版本，原文件保留。DOCX 仍走原来的文字解析路径。图片请先导出为 PDF。

## 何时使用 OCR

[PDF 分页器](../vendor/weknora-career/docreader/parser/pdf_parser.py) 逐页决定读取方式，保留原文档的页序。

| 页面 | 处理方式 |
| --- | --- |
| 文字层正常 | 直接提取原文，保留原有定位信息 |
| 图片占页面一半以上，或文字很少且包含大图 | 在本机渲染这页，识别图中文字 |
| 文字层存在大量替换字符、异常控制符、私用区字符或字体映射错误 | 忽略不可靠的文字层，识别该页可见内容 |

[字体检查](../vendor/weknora-career/docreader/private_ocr.py) 分别统计异常字符和 PDFium 报告的映射错误。任一计数同时达到 4 个和非空白字符数的 2% 就会触发识别。同一字形的两类错误不会叠加计数。该规则可容忍少量图标。若字体把原文映射为看似正常的其他文字，规则可能无法发现。

本机识别的页码标记为 `partial=true`，不会伪造单字位置。手写、模糊照片、表格、多栏排版都可能造成漏字或顺序变化。每份文件最多处理 8 个需要识别的页面，长边最多 1800 像素。整次解析受 25 秒工作进程时限约束。识别不到文字或检测到置信度低于 0.65 的行时，整次解析失败，避免把不完整的结果当成完整简历。可分拆长文件、提高扫描清晰度，或重新导出可复制的 PDF。

## 模块与运行环境

纯文字、标题和普通表格的 DOCX 经过原有压缩包及 XML 校验后，优先使用已锁定的 Mammoth 和 Markdown 转换组件。带图片、页眉页脚、合并单元格、链接等复杂内容，或转换结果有警告时，回到完整解析流程。请核对表格顺序和数字。

下一程导出的 Word 简历可再次导入。上传文件仍限 10 MiB，DOCX 解压后总计不超过 32 MiB，普通单项不超过 8 MiB。应用自带的两款中文字体较大，只有路径、长度和字体数据摘要都符合导出格式时才按原大小读取。其他超限文件请移除过大的嵌入内容或另存为 PDF。

解析时若资料访问检查超时，原任务仍会取消。只有首次任务明确返回可重试的检查超时，系统才会重新核对权限和版本，对同一份原件自动再试一次。权限变化、用户取消、文件无效和文件本身解析超时都不会触发这个重试。若仍未就绪，打开相应版本点击“重试处理 / 索引”，无需重复上传。

首次启动会加载 DOCX 转换器，并在启用 OCR 时校验模型文件。自检最多等待 90 秒，超时会给出单独的提示。处理 PDF 的独立进程不再加载无关的电子表格转换器。单份上传的解析时限仍为 25 秒。

- [pypdfium2](https://github.com/pypdfium2-team/pypdfium2) 负责读取和渲染，字体映射检查使用 [PDFium 文本 API](https://pdfium.googlesource.com/pdfium/+/refs/heads/main/public/fpdf_text.h)。
- [RapidOCR](https://github.com/RapidAI/RapidOCR) 使用本地 CPU 和随包附带的 ONNX 模型，沿用仓内 [依赖锁](../vendor/weknora-career/docreader/uv.lock) 和 [模型声明](../vendor/weknora-career/licenses/rapidocr-MODEL_LICENSES.md)。启动时校验模型哈希。识别不需要 API Key，也不会把页面传给外部 OCR 服务。
- [私有解析服务](../vendor/weknora-career/docreader/private_service.py) 在隔离的工作进程中完成识别。内置 Compose 的 reader 和 rag 均启用 `CAREER_PRIVATE_DOCREADER_OCR=true`，健康检查协议为 `career-private-docreader/v3`。升级前先等现有解析任务结束，再一起更新两个服务。仅更新一侧会导致协议不匹配。旧解析记录不会自动重写。

## 验证

在仓库根目录运行以下命令。构建阶段用禁止联网的容器测试三页合成 PDF。第一页包含原生文字，第二页有损坏的 ToUnicode 字体映射，第三页只有扫描图。测试核对实际识别出的文字、识别页数以及来源页码。

```sh
docker build -f deploy/reader.Dockerfile -t next-chapter-reader:ocr-test vendor/weknora-career
docker run --rm --network none --entrypoint python next-chapter-reader:ocr-test \
  -m unittest docreader.tests.test_career_private_parser_safety.PrivateOCRTest
```
