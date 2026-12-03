import type { Task } from '../../../shared/contracts.js'

export interface RewriteReviewContext {
  taskId: string
  status: Task['status']
  resume: { id: string; title: string; versionId: string; textSha256: string; text: string }
  proposal: { format: 'structured' | 'markdown' | 'ambiguous'; text: string | null; notes: string[]; reason: string | null }
}
export interface RewriteChange {
  kind: 'change'; id: string; before: string; after: string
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
    segments.push({ kind: 'change', id: `${start}:${end}:${proposedStart}:${proposedEnd}`, before: oldText, after: newText,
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
