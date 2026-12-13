import type { Task } from '../../../shared/contracts.js'

export interface RewriteReviewContext {
  taskId: string
  status: Task['status']
  resume: { id: string; title: string; versionId: string; textSha256: string; text: string }
  proposal: { format: 'structured' | 'markdown' | 'ambiguous'; text: string | null; notes: string[]; reason: string | null }
}
export interface RewriteChange {
  kind: 'change'; id: string; before: string; after: string; warnings: string[]
  originalStart: number; originalEnd: number; contextBefore: string; contextAfter: string
}
export type RewriteSegment = { kind: 'equal'; text: string } | RewriteChange
export interface RewriteDiff { segments: RewriteSegment[]; changes: RewriteChange[]; coarse: boolean }
const maximumText = 200_000
const lines = (text: string) => text.match(/[^\n]*\n|[^\n]+$/g) ?? []

export function validReviewContext(value: unknown, taskId: string): value is RewriteReviewContext {
  if (!value || typeof value !== 'object') return false
  const context = value as RewriteReviewContext
  return context.taskId === taskId && ['queued', 'running', 'succeeded', 'failed', 'cancelled', 'interrupted'].includes(context.status)
    && !!context.resume && typeof context.resume.id === 'string' && !!context.resume.id && typeof context.resume.title === 'string'
    && typeof context.resume.versionId === 'string' && !!context.resume.versionId && /^[a-f0-9]{64}$/.test(context.resume.textSha256)
    && typeof context.resume.text === 'string' && !!context.resume.text.trim() && context.resume.text.length <= maximumText
    && !!context.proposal && ['structured', 'markdown', 'ambiguous'].includes(context.proposal.format)
    && (context.proposal.text === null || typeof context.proposal.text === 'string' && context.proposal.text.length <= maximumText)
    && Array.isArray(context.proposal.notes) && context.proposal.notes.every(note => typeof note === 'string')
    && (context.proposal.reason === null || typeof context.proposal.reason === 'string')
}

const factRules: [string, RegExp][] = [
  ['日期或年限', /(?:19|20)\d{2}(?:[年./-]\d{1,2}月?(?:[./-]\d{1,2}日?)?)?年?|\d{1,4}\s*(?:年|个月|月|周|天)|至今/g],
  ['金额', /[¥￥$€]\s*[\d,.]{1,32}[万亿kKmM]?|[\d,.]{1,32}\s*(?:万|亿|千)?(?:元|美元|人民币|美金|港币)|\d{1,16}(?:\.\d{1,8})?[万亿]/g],
  ['数字或比例', /[+-]?\d+(?:[,.]\d+)*(?:[%％倍人家个项次台]|[kKmM]\b)?/g],
  ['公司或组织', /[\p{Script=Han}a-zA-Z0-9·]{1,32}(?:公司|集团|科技|银行|研究院|工作室)|(?:公司|雇主|单位)[:：]\s*[^\s，。|]{1,30}|[a-z0-9.]{1,40} (?:Inc\.?|Ltd\.?|Corp\.?)/giu],
  ['职级或岗位', /实习生?|初级|中级|高级|资深|专家|经理|主管|组长|总监|负责人|工程师|架构师|总裁|首席|总经理|合伙人|专员|助理|[PTLM]\d{1,2}|\b(?:junior|senior|staff|principal|director|manager|intern|VP|CTO)\b/gi],
  ['职责范围', /参与|配合|协助|支持|执行|独立|负责|带领|主管|主导|牵头|领导|统筹|管理|全权|全面|从零|端到端|全流程|\b(?:assisted|supported|led|managed|owned)\b/gi],
  ['技能或资格', /精通|熟练|掌握|熟悉|证书|资格|认证|本科|硕士|博士|任职要求|优先考虑|具备|[A-Za-z][\w+#.-]{1,32}/g],
  ['联系方式', /\[电话\]|\[邮箱\]|[\w.+-]{1,128}@[\w.-]{1,128}|1[3-9]\d{9}/g],
]

/** Local prompts for manual review. Never infer that a change is true or false. */
export function factWarnings(before: string, after: string): string[] {
  const warnings: string[] = []
  for (const [category, pattern] of factRules) {
    const original = before.match(pattern) ?? [], proposed = after.match(pattern) ?? []
    if (original.length === proposed.length && original.every((item, i) => item === proposed[i])) continue
    const show = (items: string[]) => items.length ? items.slice(0, 4).join('、') + (items.length > 4 ? ' 等' : '') : '无'
    warnings.push(`${category}：${show(original)} → ${show(proposed)}`)
  }
  if (!before.trim() && after.trim()) warnings.push('新增内容，请确认有真实经历支持。')
  if (warnings.some(warning => warning.startsWith('技能或资格') || warning.startsWith('职责范围'))) {
    warnings.push('请核实职责和技能的出处，避免把岗位要求写成个人经历。')
  }
  return warnings
}

function uniqueAnchors(before: string[], after: string[]): Array<[number, number]> {
  const original = new Map<string, { index: number; count: number }>(), proposed = new Map<string, { index: number; count: number }>()
  for (const [index, text] of before.entries()) original.set(text, { index, count: (original.get(text)?.count ?? 0) + 1 })
  for (const [index, text] of after.entries()) proposed.set(text, { index, count: (proposed.get(text)?.count ?? 0) + 1 })
  const pairs: Array<[number, number]> = []
  for (const [index, text] of before.entries()) {
    const candidate = proposed.get(text)
    if (original.get(text)?.count === 1 && candidate?.count === 1) pairs.push([index, candidate.index])
  }
  const tails: number[] = [], previous = new Int32Array(pairs.length).fill(-1)
  for (let index = 0; index < pairs.length; index++) {
    let low = 0, high = tails.length
    while (low < high) { const middle = (low + high) >>> 1; if (pairs[tails[middle]][1] < pairs[index][1]) low = middle + 1; else high = middle }
    if (low) previous[index] = tails[low - 1]
    tails[low] = index
  }
  const result: Array<[number, number]> = []
  let index = tails.at(-1) ?? -1
  while (index >= 0) { result.push(pairs[index]); index = previous[index] }
  return result.reverse()
}

/** Exact line diff with a shared allocation budget; no input text is silently truncated. */
export function createRewriteDiff(original: string, proposal: string): RewriteDiff {
  if (original.length > maximumText || proposal.length > maximumText) throw new Error('内容超过可比较上限，未截断原文。')
  const before = lines(original), after = lines(proposal), segments: RewriteSegment[] = []
  let budget = 2_000_000, coarse = false
  function equal(text: string) {
    if (!text) return
    const last = segments.at(-1)
    if (last?.kind === 'equal') last.text += text
    else segments.push({ kind: 'equal', text })
  }
  function change(start: number, end: number, proposedStart: number, proposedEnd: number) {
    const oldText = before.slice(start, end).join(''), newText = after.slice(proposedStart, proposedEnd).join('')
    if (oldText === newText) { equal(oldText); return }
    segments.push({ kind: 'change', id: `${start}:${end}:${proposedStart}:${proposedEnd}`, before: oldText, after: newText, warnings: factWarnings(oldText, newText),
      originalStart: start + 1, originalEnd: end, contextBefore: before.slice(Math.max(0, start - 2), start).join(''), contextAfter: before.slice(end, end + 2).join('') })
  }
  function region(left: number, end: number, right: number, proposedEnd: number) {
    while (left < end && right < proposedEnd && before[left] === after[right]) { equal(before[left]); left++; right++ }
    let suffix = 0
    while (left < end - suffix && right < proposedEnd - suffix && before[end - suffix - 1] === after[proposedEnd - suffix - 1]) suffix++
    const bottom = end - suffix, far = proposedEnd - suffix, n = bottom - left, m = far - right
    if (!n || !m) change(left, bottom, right, far)
    else if (n * m > budget || n + m > 8000) { coarse = true; change(left, bottom, right, far) }
    else {
      budget -= n * m
      const width = m + 1, table = new Uint32Array((n + 1) * width)
      for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--) table[i * width + j] = before[left + i] === after[right + j] ? table[(i + 1) * width + j + 1] + 1 : Math.max(table[(i + 1) * width + j], table[i * width + j + 1])
      let i = 0, j = 0, oldStart = left, newStart = right
      while (i < n || j < m) {
        if (i < n && j < m && before[left + i] === after[right + j]) {
          change(oldStart, left + i, newStart, right + j); equal(before[left + i]); i++; j++; oldStart = left + i; newStart = right + j
        } else if (j < m && (i >= n || table[i * width + j + 1] >= table[(i + 1) * width + j])) j++
        else i++
      }
      change(oldStart, bottom, newStart, far)
    }
    equal(before.slice(bottom, end).join(''))
  }
  const anchors = before.length + after.length <= 20_000 ? uniqueAnchors(before, after) : []
  let left = 0, right = 0
  for (const [oldIndex, newIndex] of anchors) { region(left, oldIndex, right, newIndex); equal(before[oldIndex]); left = oldIndex + 1; right = newIndex + 1 }
  region(left, before.length, right, after.length)
  const changes = segments.filter((segment): segment is RewriteChange => segment.kind === 'change')
  return { segments, changes, coarse }
}
export function composeRewriteDraft(diff: RewriteDiff, selected: ReadonlySet<string>): string {
  return diff.segments.map(segment => segment.kind === 'equal' ? segment.text : selected.has(segment.id) ? segment.after : segment.before).join('')
}
