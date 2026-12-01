import { readFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import PDFDocument from 'pdfkit'
import { AlignmentType, Document, Footer, HeadingLevel, LevelFormat, LevelSuffix, LineRuleType, Packer, PageNumber, Paragraph, TextRun } from 'docx'
import type { ApprovedVersion } from '../../shared/contracts.js'
import { AppError } from './errors.js'

type ExportFormat = 'pdf' | 'docx' | 'md'
interface ExportedDocument { buffer: Buffer; contentType: string; filename: string }
interface InlineText { text: string; bold: boolean }
interface LayoutBlock { kind: 'heading' | 'list' | 'paragraph' | 'blank'; level: 1 | 2 | 3; runs: InlineText[] }

const fontName = 'Noto Sans SC'
const fontPath = fileURLToPath(new URL('../assets/fonts/NotoSansSC-Regular.ttf', import.meta.url))
let fontRead: Promise<Buffer> | undefined

function chineseFont() {
  fontRead ??= readFile(fontPath).catch(error => { fontRead = undefined; throw error })
  return fontRead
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

function validateLayoutText(version: ApprovedVersion) {
  // OOXML cannot represent these control characters; reject instead of silently losing approved content.
  if (/[\u0000-\u0008\u000b\u000c\u000e-\u001f\ufffe\uffff]/u.test(version.title + version.content)) {
    throw new AppError(422, 'unsupported_export_text', '批准稿包含文档格式不支持的控制字符，请编辑后重试，或选择 Markdown 导出。')
  }
}

function inlineText(text: string): InlineText[] {
  const runs: InlineText[] = []
  // Unsupported code, links, images and tags remain literal text; none are fetched or interpreted.
  const opaque = /(`+[^`]*`+|!?\[[^\]\r\n]*\]\([^\)\r\n]*\)|<[^>\r\n]*>)/g
  for (const piece of text.split(opaque)) {
    if (!piece) continue
    if (/^(?:`|!?\[|<)/.test(piece)) { runs.push({ text: piece, bold: false }); continue }
    const emphasis = /(?<![\\*])\*\*(?!\*)(\S(?:[^*]*?\S)?)(?<!\\)\*\*(?!\*)/g
    let start = 0
    for (const match of piece.matchAll(emphasis)) {
      if (match.index > start) runs.push({ text: piece.slice(start, match.index), bold: false })
      runs.push({ text: match[1] ?? '', bold: true }); start = match.index + match[0].length
    }
    if (start < piece.length) runs.push({ text: piece.slice(start), bold: false })
  }
  return runs.length ? runs : [{ text: '', bold: false }]
}

function layoutBlocks(version: ApprovedVersion): LayoutBlock[] {
  let fence = ''
  const blocks = version.content.split(/\r\n|\r|\n/).map((line): LayoutBlock => {
    const marker = /^\s*(`{3,}|~{3,})/.exec(line)?.[1] ?? ''
    if (fence) { if (marker[0] === fence[0] && marker.length >= fence.length) fence = ''; return { kind: line ? 'paragraph' : 'blank', level: 1, runs: [{ text: line, bold: false }] } }
    if (marker) { fence = marker; return { kind: 'paragraph', level: 1, runs: [{ text: line, bold: false }] } }
    const heading = /^ {0,3}(#{1,3})[ \t]+(.*)$/.exec(line)
    if (heading) return { kind: 'heading', level: heading[1] === '#' ? 1 : heading[1] === '##' ? 2 : 3, runs: inlineText(heading[2] ?? '') }
    const list = /^ {0,3}-[ \t]+(.*)$/.exec(line)
    if (list) return { kind: 'list', level: 1, runs: inlineText(list[1] ?? '') }
    return { kind: line ? 'paragraph' : 'blank', level: 1, runs: inlineText(line) }
  })
  const first = blocks.find(block => block.kind !== 'blank')
  if (!blocks.some(block => block.kind === 'heading' && block.level === 1)) {
    if (first && first.runs.map(run => run.text).join('').trim() === version.title.trim()) { first.kind = 'heading'; first.level = 1 }
    else blocks.unshift({ kind: 'heading', level: 1, runs: [{ text: version.title, bold: false }] })
  }
  return blocks
}

function blockStyle(block: LayoutBlock) {
  if (block.kind === 'heading') return block.level === 1 ? { size: 21, before: 0, after: 8 } : block.level === 2 ? { size: 12.5, before: 9, after: 5 } : { size: 10.5, before: 6, after: 4 }
  return { size: 10.5, before: 0, after: block.kind === 'list' ? 3 : 4 }
}

function pdfBlock(document: PDFKit.PDFDocument, block: LayoutBlock) {
  if (block.kind === 'blank') { document.y += 4; return }
  const style = blockStyle(block), margin = document.page.margins.left
  document.font(fontName).fontSize(style.size).fillColor('#252523').strokeColor('#252523').lineWidth(0.16)
  const needed = document.currentLineHeight(true) + (block.kind === 'heading' ? 18 : 0)
  if (document.y + style.before + needed > document.page.height - document.page.margins.bottom) document.addPage()
  if (document.y > document.page.margins.top) document.y += style.before
  const x = margin + (block.kind === 'list' ? 13 : 0), y = document.y
  if (block.kind === 'list') document.text('•', margin + 2, y, { lineBreak: false })
  for (const [index, run] of block.runs.entries()) {
    const options = { width: document.page.width - document.page.margins.right - x, lineGap: 2.2, paragraphGap: 0, continued: index < block.runs.length - 1, fill: true, stroke: run.bold || block.kind === 'heading' }
    if (index === 0) document.text(run.text, x, y, options)
    else document.text(run.text, options)
  }
  document.x = margin; document.y += style.after
}

function pdfPageNumbers(document: PDFKit.PDFDocument) {
  const pages = document.bufferedPageRange()
  for (let index = pages.start; index < pages.start + pages.count; index++) {
    document.switchToPage(index)
    const bottomMargin = document.page.margins.bottom
    document.page.margins.bottom = 0
    document.font(fontName).fontSize(8).fillColor('#6c6a64').text(`${index + 1} / ${pages.count}`, 48, document.page.height - 32, { width: document.page.width - 96, align: 'center', lineBreak: false })
    document.page.margins.bottom = bottomMargin
  }
}

async function exportPdf(version: ApprovedVersion): Promise<Buffer> {
  const font = await chineseFont()
  return new Promise((resolve, reject) => {
    const document = new PDFDocument({ size: 'A4', margins: { top: 48, right: 48, bottom: 52, left: 48 }, bufferPages: true, info: { Title: version.title, Creator: '下一程', Producer: 'Next Chapter approved-content export' } })
    const chunks: Buffer[] = []
    document.on('data', (chunk: Buffer) => chunks.push(chunk))
    document.on('end', () => resolve(Buffer.concat(chunks)))
    document.on('error', reject)
    try {
      document.registerFont(fontName, font).font(fontName)
      for (const block of layoutBlocks(version)) pdfBlock(document, block)
      pdfPageNumbers(document)
      document.end()
    } catch (error) { document.destroy(); reject(error) }
  })
}

async function exportDocx(version: ApprovedVersion): Promise<Buffer> {
  const font = await chineseFont()
  const headingLevels = { 1: HeadingLevel.HEADING_1, 2: HeadingLevel.HEADING_2, 3: HeadingLevel.HEADING_3 }
  const body = layoutBlocks(version).map(block => {
    const style = blockStyle(block)
    return new Paragraph({
      children: block.runs.map(run => new TextRun({ text: run.text, bold: run.bold || block.kind === 'heading', font: { ascii: fontName, hAnsi: fontName, eastAsia: fontName, cs: fontName }, size: style.size * 2, color: '252523' })),
      ...(block.kind === 'heading' ? { heading: headingLevels[block.level], keepNext: true } : {}),
      ...(block.kind === 'list' ? { numbering: { reference: 'resume-bullets', level: 0 } } : {}),
      wordWrap: true, overflowPunctuation: false, widowControl: true,
      spacing: block.kind === 'blank' ? { line: 80, lineRule: LineRuleType.EXACT, before: 0, after: 0 } : { line: 288, before: style.before * 20, after: style.after * 20 },
    })
  })
  const document = new Document({
    title: version.title, creator: '下一程', description: '用户确认内容的新排版导出，不还原原始文件版式。',
    fonts: [{ name: fontName, data: font }],
    numbering: { config: [{ reference: 'resume-bullets', levels: [{ level: 0, format: LevelFormat.BULLET, text: '•', suffix: LevelSuffix.SPACE, alignment: AlignmentType.LEFT, style: { run: { font: fontName }, paragraph: { indent: { left: 260, hanging: 180 } } } }] }] },
    styles: {
      default: {
        document: {
          run: { font: { ascii: fontName, hAnsi: fontName, eastAsia: fontName, cs: fontName }, size: 21, color: '252523' },
          paragraph: { spacing: { line: 300, after: 70 } },
        },
      },
    },
    sections: [{
      properties: { page: { size: { width: 11906, height: 16838 }, margin: { top: 960, bottom: 1040, left: 960, right: 960 } } },
      footers: { default: new Footer({ children: [new Paragraph({ alignment: AlignmentType.CENTER, children: [new TextRun({ children: [PageNumber.CURRENT, ' / ', PageNumber.TOTAL_PAGES], font: fontName, size: 16, color: '6C6A64' })] })] }) },
      children: body,
    }],
  })
  return Packer.toBuffer(document)
}

/** Export approved content with conservative Markdown styling; MD preserves original bytes. Ownership is checked by the caller. */
export async function exportApproved(version: ApprovedVersion, format: ExportFormat): Promise<ExportedDocument> {
  const filename = exportFilename(version.title, version.version, format)
  if (format === 'md') return { buffer: Buffer.from(version.content, 'utf8'), contentType: 'text/markdown; charset=utf-8', filename }
  validateLayoutText(version)
  if (format === 'pdf') return { buffer: await exportPdf(version), contentType: 'application/pdf', filename }
  if (format === 'docx') return { buffer: await exportDocx(version), contentType: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', filename }
  throw new AppError(422, 'unsupported_export_format', '请选择 PDF、DOCX 或 Markdown 格式。')
}
