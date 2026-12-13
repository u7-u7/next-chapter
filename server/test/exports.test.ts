import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { mkdtemp, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { spawnSync } from 'node:child_process'
import test from 'node:test'
import type { ApprovedVersion } from '../../shared/contracts.js'
import { exportApproved } from '../src/exports.js'

// Inspect the archive with the same ZIP codec already owned by the DOCX dependency.
const docxRequire = createRequire(import.meta.resolve('docx'))
const { unzipSync } = docxRequire('fflate') as { unzipSync(data: Uint8Array): Record<string, Uint8Array> }
const version = (content = '第一段真实中文经历。\nSecond paragraph: TypeScript and API design.'): ApprovedVersion => ({ id: 'synthetic-approved', resumeId: 'synthetic-resume', taskId: 'synthetic-task', title: '合成中文批准稿', content, version: 3, createdAt: '2026-12-01T00:00:00Z' })
const longContent = Array.from({ length: 110 }, (_, index) => `第${String(index).padStart(3, '0')}段 合成中文资料，保留真实表述，不编造项目收益。English evidence ${index}: API design, ownership, validation. 特殊符号 <>& " ' 保留。`).join('\n\n') + '\n全文结束 FINAL-CONTENT-MARKER'
function docxVisibleText(xml: string) {
  return [...xml.matchAll(/<w:t\b[^>]*>([\s\S]*?)<\/w:t>/g)].map(match => (match[1] ?? '').replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&quot;/g, '"').replace(/&apos;/g, "'").replace(/&amp;/g, '&')).join('')
}

test('Markdown preserves approved UTF-8 bytes including line endings and never injects a title', async () => {
  const content = '# 原文标题\r\n\r\n中文 **批准内容**\t<>&\n最后一行\n'
  const result = await exportApproved(version(content), 'md')
  assert.deepEqual(result.buffer, Buffer.from(content, 'utf8'))
  assert.equal(result.contentType, 'text/markdown; charset=utf-8')
})

test('export filenames remove header/path control characters while keeping a bounded human-readable name', async () => {
  const input = version('正文')
  input.title = '../中文\r\nX-Header: injected/\\\u202e' + '长标题'.repeat(150)
  const result = await exportApproved(input, 'md')
  assert.doesNotMatch(result.filename, /[\p{C}\p{Zl}\p{Zp}/\\:*?"<>|]/u)
  assert.ok(Buffer.byteLength(result.filename, 'utf8') < 220)
  assert.match(result.filename, /中文/)
  assert.ok(result.filename.endsWith('-v3.md'))
})

test('DOCX contains every approved line, A4 pagination settings, and the redistributable Chinese font', async () => {
  const result = await exportApproved(version(longContent), 'docx')
  const archive = unzipSync(result.buffer)
  const xml = Buffer.from(archive['word/document.xml'] ?? []).toString('utf8')
  assert.match(xml, /w:w="11906"/)
  assert.match(xml, /w:h="16838"/)
  for (let index = 0; index < 110; index++) assert.ok(xml.includes(`第${String(index).padStart(3, '0')}段 合成中文资料`), `Missing paragraph ${index}`)
  assert.ok(xml.includes('全文结束 FINAL-CONTENT-MARKER'))
  assert.ok(xml.includes('&lt;&gt;') && xml.includes('&amp;'))
  assert.equal(docxVisibleText(xml), version().title + longContent.replace(/\n/g, ''))
  assert.ok(Object.keys(archive).some(name => /^word\/fonts\/font\d+\.odttf$/.test(name)))
  assert.match(Buffer.from(archive['word/fontTable.xml'] ?? []).toString('utf8'), /Noto Sans SC/)
})

test('PDF paginates the entire long Chinese/English content instead of clipping a single page', async () => {
  const result = await exportApproved(version(longContent), 'pdf')
  assert.equal(result.buffer.subarray(0, 5).toString('ascii'), '%PDF-')
  const objects = result.buffer.toString('latin1')
  assert.ok((objects.match(/\/Type \/Page\b/g) ?? []).length > 3)
  assert.match(objects, /\/ToUnicode/)
  assert.match(objects, /\/FontFile2/)
})

test('PDF text extraction retains all paragraph markers, Chinese glyph mappings, and the final content', async t => {
  const python = process.env.PDF_VALIDATION_PYTHON ?? 'python3'
  const probe = spawnSync(python, ['-c', 'import pypdf'], { encoding: 'utf8', timeout: 10000 })
  if (probe.status !== 0) { t.skip('pypdf unavailable; set PDF_VALIDATION_PYTHON for the extraction regression'); return }
  const directory = await mkdtemp(join(tmpdir(), 'next-chapter-export-'))
  try {
    const pdf = await exportApproved(version(longContent), 'pdf')
    await writeFile(join(directory, 'approved.pdf'), pdf.buffer)
    const check = spawnSync(python, ['-c', 'from pypdf import PdfReader; import sys; r=PdfReader(sys.argv[1]); print("\\n".join(p.extract_text() for p in r.pages))', join(directory, 'approved.pdf')], { encoding: 'utf8', maxBuffer: 4 * 1024 * 1024, timeout: 30000 })
    assert.equal(check.status, 0, check.stderr)
    const extracted = check.stdout.replace(/\s+/g, '')
    assert.ok(extracted.includes('合成中文批准稿'))
    for (let index = 0; index < 110; index++) assert.ok(extracted.includes(`第${String(index).padStart(3, '0')}段合成中文资料`), `Missing extracted paragraph ${index}`)
    assert.ok(extracted.includes('全文结束FINAL-CONTENT-MARKER'))
    assert.ok(extracted.includes('特殊符号<>&"\'保留。'))
  } finally { await rm(directory, { recursive: true, force: true }) }
})

test('layout formats reject unsupported control characters instead of silently deleting approved text', async () => {
  for (const format of ['pdf', 'docx'] as const) await assert.rejects(exportApproved(version('第一行\u0000最后一行'), format), { code: 'unsupported_export_text' })
  assert.equal((await exportApproved(version('第一行\u0000最后一行'), 'md')).buffer.toString('utf8'), '第一行\u0000最后一行')
})

test('resume Markdown becomes readable headings, lists and emphasis in PDF/DOCX while MD stays exact', async t => {
  const python = process.env.PDF_VALIDATION_PYTHON ?? 'python3'
  const probe = spawnSync(python, ['-c', 'import pypdf'], { encoding: 'utf8', timeout: 10000 })
  if (probe.status !== 0) { t.skip('pypdf unavailable; set PDF_VALIDATION_PYTHON for the Markdown rendering regression'); return }
  const content = '# 合成候选人\n\n**求职意向：Go 后端开发工程师**\n\n## 专业技能\n- **Go**：接口设计和异常处理\n- **Redis**：查询结果缓存\n\n## 项目经历\n### 合成订单服务 | 2025.01-2025.06\n- 保留原始内容 <>& " \' 与 URL https://example.invalid/profile?x=1&y=2\n\n__未支持的语法原样保留__\n<img src="https://example.invalid/image.png">\n![只显示文字](https://example.invalid/image.png)\n最后一段 FINAL-CONTENT-MARKER\n'
  const approved = { ...version(content), title: '文件标题不应重复放大' }
  const markdown = await exportApproved(approved, 'md')
  assert.deepEqual(markdown.buffer, Buffer.from(content, 'utf8'))
  const word = await exportApproved(approved, 'docx')
  const xml = Buffer.from(unzipSync(word.buffer)['word/document.xml'] ?? []).toString('utf8')
  const wordText = docxVisibleText(xml)
  assert.match(xml, /w:val="Heading1"/)
  assert.match(xml, /w:val="Heading2"/)
  assert.match(xml, /w:val="Heading3"/)
  assert.match(xml, /<w:numPr>/)
  assert.match(xml, /<w:b\b/)
  const directory = await mkdtemp(join(tmpdir(), 'next-chapter-markdown-export-'))
  try {
    await writeFile(join(directory, 'approved.pdf'), (await exportApproved(approved, 'pdf')).buffer)
    const check = spawnSync(python, ['-c', 'from pypdf import PdfReader; import sys; print("\\n".join(p.extract_text() for p in PdfReader(sys.argv[1]).pages))', join(directory, 'approved.pdf')], { encoding: 'utf8', timeout: 30000 })
    assert.equal(check.status, 0, check.stderr)
    for (const visible of [wordText, check.stdout]) {
      const compact = visible.replace(/\s+/g, '')
      for (const phrase of ['合成候选人', '求职意向：Go后端开发工程师', '专业技能', '接口设计和异常处理', '2025.01-2025.06', 'https://example.invalid/profile?x=1&y=2', '__未支持的语法原样保留__', '<imgsrc="https://example.invalid/image.png">', '![只显示文字](https://example.invalid/image.png)', '最后一段FINAL-CONTENT-MARKER']) assert.ok(compact.includes(phrase), `Missing visible text: ${phrase}`)
      assert.doesNotMatch(visible, /\*\*|^#{1,3}\s/m)
      assert.ok(!visible.includes(approved.title), 'Body H1 replaces the separate file title')
    }
  } finally { await rm(directory, { recursive: true, force: true }) }
})

test('PDF preview reports the same page count as export and detects short pages, wrapped lines and lonely headings', async () => {
  const { previewResumePdf } = await import('../src/exports.js')
  const single = await previewResumePdf(version('正文'), 'plain-paper')
  assert.equal(single.pageCount, 1)
  assert.equal(single.shortLastPage, false)
  const input = version('# 测试\n' + '项目经历\n'.repeat(31) + '经'.repeat(110))
  const result = await previewResumePdf(input, 'plain-paper')
  const actual = await exportApproved(input, 'pdf', 'plain-paper')
  assert.equal(result.pageCount, (actual.buffer.toString('latin1').match(/\/Type \/Page\b/g) ?? []).length)
  assert.equal(result.pageCount, 2)
  assert.ok(result.shortLastPage)
  assert.deepEqual(result.widowPages, [2])
  assert.deepEqual((await previewResumePdf(version('# 测试\n正文\n## 教育背景'), 'plain-paper')).orphanHeadings, [1])
  await assert.rejects(previewResumePdf(input, 'unknown'), { code: 'invalid_resume_template' })
})

test('preview validates the session and returns a private PDF with no persistent download link', async t => {
  const { default: Fastify } = await import('fastify')
  const { registerPdfPreview } = await import('../src/pdf-preview.js')
  const app = Fastify()
  t.after(() => app.close())
  let checked = false
  registerPdfPreview(app, () => { checked = true })
  const response = await app.inject({ method: 'POST', url: '/api/resume/preview', payload: { title: '测试', content: '# 文本\n一页', templateId: 'plain-paper' } })
  assert.ok(checked)
  assert.equal(response.statusCode, 200)
  assert.equal(response.headers['cache-control'], 'private, no-store')
  assert.equal(response.json().pageCount, 1)
  assert.equal(Buffer.from(response.json().pdf, 'base64').subarray(0, 5).toString(), '%PDF-')
})
