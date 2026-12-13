import { readFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import PDFDocument from 'pdfkit'
import { AlignmentType, BorderStyle, Document, Footer, HeadingLevel, LevelFormat, LevelSuffix, LineRuleType, Packer, PageNumber, Paragraph, TextRun } from 'docx'
import type { IParagraphOptions } from 'docx'
import type { ApprovedVersion } from '../../shared/contracts.js'
import { defaultResumeTemplateId, getResumeBlockStyle, getResumeTemplate, parseResumeMarkdown, type ResumeBlock, type ResumeLayout } from '../../shared/resume-templates.js'
import { AppError } from './errors.js'

type ExportFormat = 'pdf' | 'docx' | 'md'
interface ExportedDocument { buffer: Buffer; contentType: string; filename: string }
const fonts = new Map<ResumeLayout['fontFamily'], Promise<Buffer>>()
const fontName = (selected: ResumeLayout) => selected.fontFamily === 'serif' ? 'Noto Serif SC' : 'Noto Sans SC'
function chineseFont(selected: ResumeLayout) {
  const existing = fonts.get(selected.fontFamily)
  if (existing) return existing
  const filename = selected.fontFamily === 'serif' ? 'NotoSerifSC-Regular.ttf' : 'NotoSansSC-Regular.ttf'
  const pending = readFile(fileURLToPath(new URL(`../assets/fonts/${filename}`, import.meta.url))).catch(error => { fonts.delete(selected.fontFamily); throw error })
  fonts.set(selected.fontFamily, pending)
  return pending
}

function exportFilename(title: string, version: number, format: ExportFormat) {
  const cleaned = title.normalize('NFKC').replace(/[\p{C}\p{Zl}\p{Zp}/\\:*?"<>|]+/gu, '-').replace(/-+/g, '-').replace(/^[.\s-]+|[.\s-]+$/g, '')
  let stem = ''
  for (const character of cleaned) {
    if (Buffer.byteLength(stem + character, 'utf8') > 160) break
    stem += character
  }
  if (!stem || /^(con|prn|aux|nul|com\d|lpt\d)$/i.test(stem)) stem = '简历批准稿'
  return `${stem}-v${version}.${format}`
}

type ResumeText = Pick<ApprovedVersion, 'title' | 'content'>
function validateLayoutText(version: ResumeText) {
  // OOXML cannot represent these control characters; reject instead of silently losing approved content.
  if (/[\u0000-\u0008\u000b\u000c\u000e-\u001f\ufffe\uffff]/u.test(version.title + version.content)) {
    throw new AppError(422, 'unsupported_export_text', '批准稿包含文档格式不支持的控制字符，请编辑后重试，或选择 Markdown 导出。')
  }
}

function pdfBlock(document: PDFKit.PDFDocument, block: ResumeBlock, selected: ResumeLayout) {
  if (block.kind === 'blank') { document.y += selected.paragraphGap; return }
  const style = getResumeBlockStyle(block, selected), margin = document.page.margins.left
  const width = document.page.width - margin - document.page.margins.right
  const title = block.kind === 'heading' && block.level === 1, section = block.kind === 'heading' && block.level === 2
  const banner = title && selected.headerStyle === 'banner', band = section && selected.sectionStyle === 'band'
  const color = banner ? '#ffffff' : block.kind === 'heading' ? selected.accent : selected.textColor
  const text = block.runs.map(run => run.text).join('')
  document.font(fontName(selected)).fontSize(style.size)
  const height = block.kind === 'heading' ? document.heightOfString(text, { width, lineGap: style.lineGap }) : document.currentLineHeight(true)
  const usableHeight = document.page.height - document.page.margins.top - document.page.margins.bottom
  const needed = Math.min(height, usableHeight - 22) + (block.kind === 'heading' ? selected.bodySize + 8 : 0)
  if (document.y + style.before + needed > document.page.height - document.page.margins.bottom && document.y > document.page.margins.top) document.addPage()
  if (document.y > document.page.margins.top) document.y += style.before
  // addPage resets the PDF graphics state; reapply text paint after choosing the page.
  document.font(fontName(selected)).fontSize(style.size).fillColor(color).strokeColor(color).lineWidth(0.16)
  const x = margin + (block.kind === 'list' ? 13 : 0), y = document.y, firstPage = document.page
  if ((banner || band) && height < usableHeight - 22) document.save().rect(margin - 6, y - 4, width + 12, height + 8).fill(banner ? selected.accent : selected.softColor).restore()
  if (section && selected.sectionStyle === 'left-bar') document.save().rect(margin - 8, y, 3, Math.min(height, usableHeight)).fill(selected.accent).restore()
  if (block.kind === 'list') document.text('•', margin + 2, y, { lineBreak: false })
  const runs = block.kind === 'heading' ? [{ text, bold: true }] : block.runs
  for (const [index, run] of runs.entries()) {
    const options = { width: width - (x - margin), align: style.align, lineGap: style.lineGap, paragraphGap: 0, continued: index < runs.length - 1, fill: true, stroke: run.bold }
    if (index === 0) document.text(run.text, x, y, options)
    else document.text(run.text, options)
  }
  if (section && selected.sectionStyle === 'rule') document.save().strokeColor(selected.accent).lineWidth(0.7).moveTo(margin, document.y + 1).lineTo(margin + width, document.y + 1).stroke().restore()
  const used = document.y - document.page.margins.top
  const singleLine = used <= (document.currentLineHeight(true) + style.lineGap) * 1.25
  document.x = margin; document.y += style.after
  return { firstPage, fill: used / usableHeight, widow: firstPage !== document.page && singleLine }
}

function pdfPageNumbers(document: PDFKit.PDFDocument, selected: ResumeLayout) {
  const pages = document.bufferedPageRange()
  for (let index = pages.start; index < pages.start + pages.count; index++) {
    document.switchToPage(index)
    const bottomMargin = document.page.margins.bottom
    document.page.margins.bottom = 0
    document.font(fontName(selected)).fontSize(8).fillColor(selected.mutedColor).text(`${index + 1} / ${pages.count}`, selected.pageMargins.left, document.page.height - 32, { width: document.page.width - selected.pageMargins.left - selected.pageMargins.right, align: 'center', lineBreak: false })
    document.page.margins.bottom = bottomMargin
  }
}

interface RenderedPdf {
  buffer: Buffer; pageCount: number; shortLastPage: boolean; widowPages: number[]; orphanHeadings: number[]
}

// Observe PDFKit's actual page breaks before numbering. Ignore trailing blank
// lines and footer positions when measuring the final page.
async function exportPdf(version: ResumeText, selected: ResumeLayout): Promise<RenderedPdf> {
  const font = await chineseFont(selected)
  return new Promise((resolve, reject) => {
    const document = new PDFDocument({ size: 'A4', margins: selected.pageMargins, bufferPages: true, info: { Title: version.title, Creator: '下一程', Producer: 'Next Chapter approved-content export' } })
    const chunks: Buffer[] = []
    document.on('data', (chunk: Buffer) => chunks.push(chunk))
    const widowPages: number[] = [], orphanHeadings: number[] = []
    let pageCount = 1, fill = 0, previousHeading = false
    document.on('end', () => resolve({ buffer: Buffer.concat(chunks), pageCount, shortLastPage: pageCount > 1 && fill < 0.2, widowPages, orphanHeadings }))
    document.on('error', reject)
    try {
      document.registerFont(fontName(selected), font).font(fontName(selected))
      for (const block of parseResumeMarkdown(version.content, version.title)) {
        const previousPage = document.page, metrics = pdfBlock(document, block, selected)
        if (!metrics) continue
        if (previousHeading && metrics.firstPage !== previousPage) orphanHeadings.push(pageCount)
        previousHeading = block.kind === 'heading'
        pageCount = document.bufferedPageRange().count; fill = metrics.fill
        if (metrics.widow) widowPages.push(pageCount)
      }
      if (previousHeading) orphanHeadings.push(pageCount)
      pdfPageNumbers(document, selected)
      document.end()
    } catch (error) { document.destroy(); reject(error) }
  })
}

export async function previewResumePdf(version: ResumeText, templateId: string) {
  const template = getResumeTemplate(templateId)
  if (!template) throw new AppError(422, 'invalid_resume_template', '所选简历模板不存在，请重新选择。')
  validateLayoutText(version)
  return exportPdf(version, template.layout)
}

const wordColor = (color: string) => color.replace(/^#/, '')
function wordDecoration(block: ResumeBlock, selected: ResumeLayout): Pick<IParagraphOptions, 'border' | 'shading'> {
  const banner = block.kind === 'heading' && block.level === 1 && selected.headerStyle === 'banner'
  const section = block.kind === 'heading' && block.level === 2
  if (banner || (section && selected.sectionStyle === 'band')) {
    const fill = wordColor(banner ? selected.accent : selected.softColor)
    const edge = { color: fill, style: BorderStyle.SINGLE, size: 1, space: 4 }
    return { shading: { fill }, border: { top: edge, bottom: edge, left: { ...edge, space: 6 }, right: { ...edge, space: 6 } } }
  }
  if (section && selected.sectionStyle === 'rule') return { border: { bottom: { color: wordColor(selected.accent), style: BorderStyle.SINGLE, size: 6, space: 3 } } }
  if (section && selected.sectionStyle === 'left-bar') return { border: { left: { color: wordColor(selected.accent), style: BorderStyle.SINGLE, size: 18, space: 7 } } }
  return {}
}
function wordParagraph(block: ResumeBlock, selected: ResumeLayout): Paragraph {
  const style = getResumeBlockStyle(block, selected), face = fontName(selected)
  const headingLevels = { 1: HeadingLevel.HEADING_1, 2: HeadingLevel.HEADING_2, 3: HeadingLevel.HEADING_3 }
  const banner = block.kind === 'heading' && block.level === 1 && selected.headerStyle === 'banner'
  const color = wordColor(banner ? '#ffffff' : block.kind === 'heading' ? selected.accent : selected.textColor)
  return new Paragraph({
    children: block.runs.map(run => new TextRun({ text: run.text, bold: run.bold || block.kind === 'heading', font: { ascii: face, hAnsi: face, eastAsia: face, cs: face }, size: style.size * 2, color })),
    ...(block.kind === 'heading' ? { heading: headingLevels[block.level], keepNext: true } : {}),
    ...(block.kind === 'list' ? { numbering: { reference: 'resume-bullets', level: 0 } } : {}),
    alignment: style.align === 'center' ? AlignmentType.CENTER : AlignmentType.LEFT,
    ...wordDecoration(block, selected), wordWrap: true, overflowPunctuation: false, widowControl: true,
    spacing: block.kind === 'blank' ? { line: Math.round(selected.paragraphGap * 20), lineRule: LineRuleType.EXACT, before: 0, after: 0 }
      : selected.id === 'plain-paper' ? { line: 288, before: Math.round(style.before * 20), after: Math.round(style.after * 20) }
        : { line: Math.round((style.size * 1.2 + selected.lineGap) * 20), lineRule: LineRuleType.AT_LEAST, before: Math.round(style.before * 20), after: Math.round(style.after * 20) },
  })
}
async function exportDocx(version: ApprovedVersion, selected: ResumeLayout): Promise<Buffer> {
  const font = await chineseFont(selected), face = fontName(selected), textColor = wordColor(selected.textColor)
  const document = new Document({
    title: version.title, creator: '下一程', description: '用户确认内容的新排版导出，不还原原始文件版式。',
    fonts: [{ name: face, data: font }],
    numbering: { config: [{ reference: 'resume-bullets', levels: [{ level: 0, format: LevelFormat.BULLET, text: '•', suffix: LevelSuffix.SPACE, alignment: AlignmentType.LEFT, style: { run: { font: face }, paragraph: { indent: { left: 260, hanging: 180 } } } }] }] },
    styles: { default: { document: { run: { font: { ascii: face, hAnsi: face, eastAsia: face, cs: face }, size: selected.bodySize * 2, color: textColor }, paragraph: { spacing: { line: 300, after: selected.paragraphGap * 20 } } } } },
    sections: [{
      properties: { page: { size: { width: 11906, height: 16838 }, margin: { top: selected.pageMargins.top * 20, bottom: selected.pageMargins.bottom * 20, left: selected.pageMargins.left * 20, right: selected.pageMargins.right * 20 } } },
      footers: { default: new Footer({ children: [new Paragraph({ alignment: AlignmentType.CENTER, children: [new TextRun({ children: [PageNumber.CURRENT, ' / ', PageNumber.TOTAL_PAGES], font: face, size: 16, color: wordColor(selected.mutedColor) })] })] }) },
      children: parseResumeMarkdown(version.content, version.title).map(block => wordParagraph(block, selected)),
    }],
  })
  return Packer.toBuffer(document)
}

/** Export approved content with conservative Markdown styling; MD preserves original bytes. Ownership is checked by the caller. */
export async function exportApproved(version: ApprovedVersion, format: ExportFormat, templateId?: string): Promise<ExportedDocument> {
  const filename = exportFilename(version.title, version.version, format)
  if (format === 'md') return { buffer: Buffer.from(version.content, 'utf8'), contentType: 'text/markdown; charset=utf-8', filename }
  const template = getResumeTemplate(templateId ?? defaultResumeTemplateId)
  if (!template) throw new AppError(422, 'invalid_resume_template', '所选简历模板不存在，请重新选择。')
  validateLayoutText(version)
  if (format === 'pdf') return { buffer: (await exportPdf(version, template.layout)).buffer, contentType: 'application/pdf', filename }
  if (format === 'docx') return { buffer: await exportDocx(version, template.layout), contentType: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', filename }
  throw new AppError(422, 'unsupported_export_format', '请选择 PDF、DOCX 或 Markdown 格式。')
}
