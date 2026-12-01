import { templateCatalog } from './template-catalog.js'

/** All geometric values are points on an A4 page (595.28 × 841.89 pt). */
export interface ResumeLayout {
  id: string; name: string; description: string
  accent: string; textColor: string; mutedColor: string; softColor: string
  fontFamily: 'sans' | 'serif'; headerStyle: 'left' | 'center' | 'banner'
  sectionStyle: 'plain' | 'rule' | 'band' | 'left-bar'; density: 'compact' | 'balanced' | 'airy'
  pageMargins: { top: number; right: number; bottom: number; left: number }
  bodySize: number; titleSize: number; sectionSize: number
  lineGap: number; paragraphGap: number; sectionGap: number
}
export interface ResumeTemplate {
  id: string; name: string; tags: string[]; sourceUrl?: string
  layoutId: string; layout: ResumeLayout; origin: 'original' | 'catalog-reference'
}
export interface ResumeInlineText { text: string; bold: boolean }
export interface ResumeBlock { kind: 'heading' | 'list' | 'paragraph' | 'blank'; level: 1 | 2 | 3; runs: ResumeInlineText[] }

const base: Omit<ResumeLayout, 'id' | 'name' | 'description'> = {
  accent: '#252523', textColor: '#252523', mutedColor: '#6c6a64', softColor: '#f1f1ee', fontFamily: 'sans', headerStyle: 'left', sectionStyle: 'plain', density: 'balanced',
  pageMargins: { top: 48, right: 48, bottom: 52, left: 48 }, bodySize: 10.5, titleSize: 21, sectionSize: 12.5, lineGap: 2.2, paragraphGap: 4, sectionGap: 9,
}
function layout(id: string, name: string, description: string, tokens: Partial<Omit<ResumeLayout, 'id' | 'name' | 'description'>> = {}): ResumeLayout {
  return { ...base, ...tokens, pageMargins: { ...base.pageMargins, ...tokens.pageMargins }, id, name, description }
}
export const layoutPresets: ResumeLayout[] = [
  layout('plain-paper', '素纸简约', '中性黑字与清楚层级，兼容原有默认排版。'),
  layout('terracotta-editorial', '陶土书页', '宋体书页感、暖陶章节线与舒展留白。', { accent: '#97563e', softColor: '#f5e7dc', fontFamily: 'serif', sectionStyle: 'rule', density: 'airy', pageMargins: { top: 50, right: 54, bottom: 54, left: 54 }, bodySize: 11, titleSize: 24, sectionSize: 13, lineGap: 2.5, paragraphGap: 5, sectionGap: 12 }),
  layout('blue-engineer', '蓝线技术', '左对齐蓝色章节线，信息紧凑而有秩序。', { accent: '#225c9a', softColor: '#eaf1f8', sectionStyle: 'rule', pageMargins: { top: 44, right: 44, bottom: 48, left: 44 }, bodySize: 10, titleSize: 23, sectionSize: 12, lineGap: 2, paragraphGap: 3.5, sectionGap: 10 }),
  layout('forest-marker', '森林边标', '深绿章节边标，快速定位经历与能力。', { accent: '#285a48', softColor: '#edf4ee', sectionStyle: 'left-bar', pageMargins: { top: 48, right: 46, bottom: 50, left: 46 }, titleSize: 23, sectionSize: 12.5, lineGap: 2.4, paragraphGap: 4, sectionGap: 11 }),
  layout('ink-center', '墨色居中', '居中宋体标题与克制黑色分割线。', { accent: '#202020', softColor: '#f0f0ed', fontFamily: 'serif', headerStyle: 'center', sectionStyle: 'rule', pageMargins: { top: 48, right: 50, bottom: 52, left: 50 }, titleSize: 23, lineGap: 2.3, sectionGap: 10 }),
  layout('navy-banner', '深海页眉', '深蓝姓名条与简明正文，强调正式感。', { accent: '#20374f', softColor: '#e8eef4', headerStyle: 'banner', titleSize: 22, sectionSize: 12.5, paragraphGap: 4, sectionGap: 11 }),
  layout('lavender-sections', '紫灰分区', '居中姓名与淡紫章节底色，柔和分隔信息。', { accent: '#64517b', softColor: '#f0ebf5', headerStyle: 'center', sectionStyle: 'band', pageMargins: { top: 46, right: 48, bottom: 50, left: 48 }, bodySize: 10.5, titleSize: 23, sectionSize: 12, lineGap: 2.3, sectionGap: 11 }),
  layout('amber-start', '琥珀新程', '暖棕姓名条与浅米章节块，适合精简内容。', { accent: '#815923', softColor: '#f4eddf', headerStyle: 'banner', sectionStyle: 'band', pageMargins: { top: 46, right: 50, bottom: 50, left: 50 }, bodySize: 11, titleSize: 23, sectionSize: 12.5, paragraphGap: 4.5, sectionGap: 10 }),
  layout('teal-compact', '青绿紧凑', '窄页边距、较密正文与青绿边标。', { accent: '#24666a', softColor: '#e9f2f2', sectionStyle: 'left-bar', density: 'compact', pageMargins: { top: 36, right: 38, bottom: 42, left: 38 }, bodySize: 9.5, titleSize: 20, sectionSize: 11.5, lineGap: 1.7, paragraphGap: 2.5, sectionGap: 7 }),
  layout('burgundy-airy', '酒红留白', '宋体正文、居中姓名与酒红章节底色。', { accent: '#7c3547', softColor: '#f4e9ed', fontFamily: 'serif', headerStyle: 'center', sectionStyle: 'band', density: 'airy', pageMargins: { top: 54, right: 56, bottom: 56, left: 56 }, bodySize: 11, titleSize: 24, sectionSize: 13, lineGap: 3, paragraphGap: 5, sectionGap: 13 }),
]
export const defaultResumeTemplateId = 'plain-paper'
export function getResumeLayout(id: string): ResumeLayout | undefined { return layoutPresets.find(item => item.id === id) }

function catalogLayout(entry: { id: string; name: string; tags: string[] }): ResumeLayout {
  const words = `${entry.name} ${entry.tags.join(' ')}`.toLowerCase()
  const preferred = /学术|科研|研究|教师|教育/.test(words) ? 'ink-center'
    : /设计|创意|艺术|新媒体/.test(words) ? 'lavender-sections'
      : /金融|银行|财务|审计|行政|管理/.test(words) ? 'navy-banner'
        : /运营|市场|营销|产品/.test(words) ? 'terracotta-editorial'
          : /前端|后端|java|开发|算法|数据|测试|运维|agent/.test(words) ? 'blue-engineer' : undefined
  const chosen = preferred ? getResumeLayout(preferred) : layoutPresets[[...entry.id].reduce((sum, character) => sum + character.charCodeAt(0), 0) % layoutPresets.length]
  return chosen ?? layoutPresets[0]
}
export const resumeTemplates: ResumeTemplate[] = [
  ...layoutPresets.map(item => ({ id: item.id, name: item.name, tags: ['原创版式', item.fontFamily === 'serif' ? '宋体' : '无衬线', item.density === 'compact' ? '紧凑' : item.density === 'airy' ? '留白' : '标准'], layoutId: item.id, layout: item, origin: 'original' as const })),
  ...templateCatalog.map(entry => { const selected = catalogLayout(entry); return { ...entry, tags: [...entry.tags], layoutId: selected.id, layout: selected, origin: 'catalog-reference' as const } }),
]
export function getResumeTemplate(id: string): ResumeTemplate | undefined { return resumeTemplates.find(item => item.id === id) }

function inlineText(text: string): ResumeInlineText[] {
  const runs: ResumeInlineText[] = []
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
/** Safe text-only structure for preview and export; unsupported syntax stays literal. */
export function parseResumeMarkdown(content: string, title?: string): ResumeBlock[] {
  let fence = ''
  const blocks = content.split(/\r\n|\r|\n/).map((line): ResumeBlock => {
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
  if (title && !blocks.some(block => block.kind === 'heading' && block.level === 1)) {
    if (first && first.runs.map(run => run.text).join('').trim() === title.trim()) { first.kind = 'heading'; first.level = 1 }
    else blocks.unshift({ kind: 'heading', level: 1, runs: [{ text: title, bold: false }] })
  }
  return blocks
}
export function getResumeBlockStyle(block: ResumeBlock, selected: ResumeLayout) {
  const title = block.kind === 'heading' && block.level === 1
  const size = block.kind === 'heading' ? block.level === 1 ? selected.titleSize : block.level === 2 ? selected.sectionSize : selected.bodySize : selected.bodySize
  const before = block.kind === 'heading' ? block.level === 1 ? 0 : block.level === 2 ? selected.sectionGap : selected.sectionGap * 2 / 3 : 0
  const after = block.kind === 'heading' ? block.level === 1 ? selected.paragraphGap * 2 : block.level === 2 ? selected.paragraphGap + 1 : selected.paragraphGap : block.kind === 'list' ? Math.max(2, selected.paragraphGap - 1) : selected.paragraphGap
  return { size, before, after, lineGap: selected.lineGap, align: title && selected.headerStyle === 'center' ? 'center' as const : 'left' as const }
}
