import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { mkdtemp, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { spawnSync } from 'node:child_process'
import test from 'node:test'
import { templateCatalog } from '../../shared/template-catalog.js'
import { getResumeTemplate, layoutPresets, parseResumeMarkdown, resumeTemplates } from '../../shared/resume-templates.js'
import { exportApproved } from '../src/exports.js'
import type { ApprovedVersion } from '../../shared/contracts.js'

const docxRequire = createRequire(import.meta.resolve('docx'))
const { unzipSync } = docxRequire('fflate') as { unzipSync(input: Uint8Array, options: { filter(file: { name: string }): boolean }): Record<string, Uint8Array> }
const sample: ApprovedVersion = { id: 'template-synthetic', resumeId: 'synthetic', taskId: 'synthetic', title: '合成简历版式验收', version: 1, createdAt: '2026-12-01T00:00:00Z', content: '# 合成候选人\n\n**求职意向：软件开发工程师**\n\n## 专业技能\n- **Go / TypeScript**：接口实现与验证。\n- **PostgreSQL**：保留真实证据，不编造收益。\n\n## 项目经历\n### 合成服务 | 2025.01-2025.06\n- 普通文本、日期、URL https://example.invalid/a?x=1&y=2 与 <>& 特殊符号保持完整。\n\n## 教育经历\n合成大学，计算机专业。\n全文结束 FINAL-TEMPLATE-MARKER' }
function textNodes(xml: string) { return [...xml.matchAll(/<w:t\b[^>]*>([\s\S]*?)<\/w:t>/g)].map(match => (match[1] ?? '').replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&quot;/g, '"').replace(/&apos;/g, "'").replace(/&amp;/g, '&')).join('') }

test('reference catalog keeps exact public metadata and maps to distinct original layout presets', () => {
  assert.equal(layoutPresets.length, 10)
  assert.equal(new Set(layoutPresets.map(item => item.id)).size, 10)
  assert.equal(new Set(layoutPresets.map(({ id: _id, name: _name, description: _description, ...tokens }) => JSON.stringify(tokens))).size, 10)
  assert.equal(resumeTemplates.filter(item => item.origin === 'catalog-reference').length, templateCatalog.length)
  assert.equal(resumeTemplates.filter(item => item.origin === 'original').length, 10)
  assert.equal(new Set(resumeTemplates.map(item => item.id)).size, resumeTemplates.length)
  for (const entry of templateCatalog) {
    const template = getResumeTemplate(entry.id)
    assert.ok(template)
    assert.equal(template.name, entry.name)
    assert.deepEqual(template.tags, entry.tags)
    assert.equal(template.sourceUrl, entry.sourceUrl)
    assert.ok(layoutPresets.some(layout => layout.id === template.layoutId))
  }
})

test('all ten PDF/DOCX layouts preserve visible content and apply their own font, alignment, decoration and margins', async () => {
  const expectedText = parseResumeMarkdown(sample.content, sample.title).flatMap(block => block.runs.map(run => run.text)).join('')
  for (const layout of layoutPresets) {
    const word = await exportApproved(sample, 'docx', layout.id)
    const archive = unzipSync(word.buffer, { filter: file => file.name === 'word/document.xml' || file.name === 'word/fontTable.xml' })
    const xml = Buffer.from(archive['word/document.xml'] ?? []).toString('utf8')
    assert.equal(textNodes(xml), expectedText, layout.id)
    assert.ok(xml.includes(`w:left="${layout.pageMargins.left * 20}"`), `${layout.id}: margin`)
    assert.ok(xml.includes(`w:val="${layout.accent.slice(1)}"`), `${layout.id}: heading color`)
    assert.ok(Buffer.from(archive['word/fontTable.xml'] ?? []).toString().includes(layout.fontFamily === 'serif' ? 'Noto Serif SC' : 'Noto Sans SC'), `${layout.id}: font`)
    if (layout.headerStyle === 'center') assert.ok(xml.includes('w:val="center"'), `${layout.id}: centered title`)
    if (layout.headerStyle === 'banner') assert.ok(xml.includes(`w:fill="${layout.accent.slice(1)}"`), `${layout.id}: title banner`)
    if (layout.sectionStyle === 'band') assert.ok(xml.includes(`w:fill="${layout.softColor.slice(1)}"`), `${layout.id}: section band`)
    if (layout.sectionStyle === 'rule') assert.ok(xml.includes('<w:bottom'), `${layout.id}: section rule`)
    if (layout.sectionStyle === 'left-bar') assert.ok(xml.includes('<w:left'), `${layout.id}: section border`)
    const pdf = await exportApproved(sample, 'pdf', layout.id)
    assert.equal(pdf.buffer.subarray(0, 5).toString(), '%PDF-')
    assert.ok(pdf.buffer.length < 300_000, `${layout.id}: PDF must subset its CJK font rather than embed the entire asset`)
    assert.deepEqual((await exportApproved(sample, 'md', layout.id)).buffer, Buffer.from(sample.content))
  }
})

test('multiple-page exports retain every Chinese/English paragraph across every layout and font family', async t => {
  const python = process.env.PDF_VALIDATION_PYTHON ?? 'python3'
  if (spawnSync(python, ['-c', 'import pypdf'], { encoding: 'utf8', timeout: 10000 }).status !== 0) { t.skip('pypdf unavailable; set PDF_VALIDATION_PYTHON for the template extraction regression'); return }
  const directory = await mkdtemp(join(tmpdir(), 'next-chapter-template-export-'))
  const content = '# 多页中文合成候选人\n\n' + Array.from({ length: 55 }, (_, index) => `## 第${String(index).padStart(2, '0')}章节\n- **合成经历${index}**：中文能力证据，保留每一段文字。English ownership and validation ${index}.\n`).join('\n') + '\n全文结束 FINAL-MULTIPAGE-MARKER'
  try {
    for (const layout of layoutPresets) {
      const pdf = await exportApproved({ ...sample, content }, 'pdf', layout.id)
      const path = join(directory, `${layout.id}.pdf`); await writeFile(path, pdf.buffer)
      const result = spawnSync(python, ['-c', `from pypdf import PdfReader
import sys,json
r=PdfReader(sys.argv[1]); first=[]
for page in r.pages:
 color=[0,0,0]; width=1; stack=[]
 for operands,operator in page.get_contents().operations:
  if operator==b'q': stack.append((color[:],width))
  elif operator==b'Q': color,width=stack.pop() if stack else ([0,0,0],1)
  elif operator in (b'rg',b'scn') and len(operands)==3: color=[float(v) for v in operands]
  elif operator==b'w': width=float(operands[0])
  elif operator in (b'Tj',b'TJ'): break
 first.append({'text':page.extract_text().splitlines()[0],'color':color,'width':width})
print(json.dumps({'pages':len(r.pages),'text':'\\n'.join(p.extract_text() for p in r.pages),'first':first},ensure_ascii=False))`, path], { encoding: 'utf8', timeout: 30000, maxBuffer: 4 * 1024 * 1024 })
      assert.equal(result.status, 0, result.stderr)
      const extracted: { pages: number; text: string; first: { text: string; color: number[]; width: number }[] } = JSON.parse(result.stdout)
      assert.ok(extracted.pages > 1, layout.id)
      const compact = extracted.text.replace(/\s+/g, '')
      for (let index = 0; index < 55; index++) assert.ok(compact.includes(`第${String(index).padStart(2, '0')}章节`), `${layout.id}: missing paragraph ${index}`)
      assert.ok(compact.includes('全文结束FINAL-MULTIPAGE-MARKER'), layout.id)
      const accent = [1, 3, 5].map(index => Number.parseInt(layout.accent.slice(index, index + 2), 16) / 255)
      const continuedHeadings = extracted.first.slice(1).filter(item => /^第\d{2}章节/.test(item.text.replace(/\s+/g, '')))
      assert.ok(continuedHeadings.length > 0, `${layout.id}: fixture must exercise a heading after a page break`)
      for (const first of continuedHeadings) {
        assert.ok(first.color.every((value, index) => Math.abs(value - (accent[index] ?? 0)) < 0.002), `${layout.id}: a new page must retain heading color`)
        assert.ok(Math.abs(first.width - 0.16) < 0.001, `${layout.id}: a new page must retain the thin heading stroke`)
      }
    }
  } finally { await rm(directory, { recursive: true, force: true }) }
})

test('unknown layout selection is rejected for formatted exports instead of silently switching layout', async () => {
  for (const format of ['pdf', 'docx'] as const) await assert.rejects(exportApproved(sample, format, 'missing-layout'), { code: 'invalid_resume_template' })
})
