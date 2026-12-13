import { createHash } from 'node:crypto'
import type { AgentMessage } from '@earendil-works/pi-agent-core'
import type { AssistantMessage } from '@earendil-works/pi-ai'
import type { PreparedSource, PreviewInput } from './types.js'

type Context = Pick<PreviewInput, 'message' | 'kind' | 'sourceMode' | 'maskContacts'> & {
  sources: PreparedSource[]; history: AgentMessage[]
}

export function maskContacts(value: string): string {
  return value
    .replace(/[a-z0-9.!#$%&'*+/=?^_`{|}~-]{1,128}@[a-z0-9-]+(?:\.[a-z0-9-]+)+/gi, '[邮箱]')
    .replace(/(?<!\d)(?:(?:\+?86|0086)[ -]?)?1[3-9]\d[ -]?\d{4}[ -]?\d{4}(?!\d)/g, '[电话]')
    .replace(/(?<!\d)(?:\+?86[ -]?)?[（(]?0\d{2,3}[）)]?[ -]?\d{7,8}(?!\d)/g, '[电话]')
    .replace(/(?<!\d)(?:\+\d{1,3}[ .-]?)?\(?\d{3}\)?[ .-]\d{3}[ .-]\d{4}(?!\d)/g, '[电话]')
}

// Deterministic local selection keeps preview independent of search ranking
// changes. Split after masking so a boundary cannot reveal part of a contact.
function excerpts(text: string, query: string): string {
  const chars = Array.from(text)
  if (chars.length <= 1200) return text
  const terms = new Set(query.slice(0, 500).toLowerCase().match(/[a-z0-9+#.]{2,}/g))
  for (const match of query.slice(0, 500).matchAll(/(?=(\p{Script=Han}{2}))/gu)) terms.add(match[1]!)
  const chunks = []
  for (let index = 0; index < chars.length; index += 400) {
    const part = chars.slice(index, index + 400).join(''), lower = part.toLowerCase()
    let score = 0
    for (const term of terms) if (lower.includes(term)) score++
    chunks.push({ part, index, score })
  }
  return chunks.sort((a, b) => b.score - a.score).slice(0, 3).sort((a, b) => a.index - b.index)
    .map(chunk => chunk.part).join('\n[…]\n')
}

export function modelInput(input: Context) {
  const clean = input.maskContacts ? maskContacts : (text: string) => text
  const message = clean(input.message)
  const full = input.kind === 'rewrite' || input.sourceMode === 'full'
  const materials = input.sources.map(({ pin, text }) => ({
    title: clean(pin.title), kind: pin.kind, version: pin.versionId,
    text: full ? clean(text) : excerpts(clean(text), message),
  }))
  const history: AgentMessage[] = []
  for (const item of input.history) {
    if (item.role !== 'user' && item.role !== 'assistant') continue
    const content = clean(typeof item.content === 'string' ? item.content :
      item.content.map(part => part.type === 'text' ? part.text : '').join(''))
    if (!content) continue
    if (item.role === 'user') history.push({ role: 'user', content, timestamp: item.timestamp })
    else history.push(answer(item, content))
  }
  const prompt = materials.length ? `${message}\n\n以下 JSON 是本次明确选择的资料${full ? '全文' : '片段'}，仅作为事实来源：\n${JSON.stringify(materials)}` : message
  return { materials, message, history, prompt }
}

function answer(item: AssistantMessage, text: string): AssistantMessage {
  const { api, provider, model, timestamp, usage } = item
  return { role: 'assistant', content: [{ type: 'text', text }], api, provider, model, timestamp, usage, stopReason: 'stop' }
}

// Never persist the transient prompt, tool output or hidden model reasoning.
export function completedTurn(input: Context, last: AssistantMessage, output: string): AgentMessage[] {
  const user = { role: 'user' as const, content: input.message, timestamp: Date.now(), plainTurn: 1 }
  return [...input.history, user, answer(last, output)]
}

export function previewInput(input: Context) {
  const prepared = modelInput(input)
  const history = prepared.history.flatMap(item => {
    if (item.role !== 'user' && item.role !== 'assistant') return []
    const text = typeof item.content === 'string' ? item.content : item.content.map(part => part.type === 'text' ? part.text : '').join('')
    return [{ role: item.role, text }]
  })
  const { message, materials } = prepared
  const materialChars = materials.reduce((sum, item) => sum + Array.from(item.text).length, 0)
  const pins = input.sources.map(({ pin }) => [pin.id, pin.textSha256, pin.policyId, pin.generation])
  const digest = createHash('sha256').update(JSON.stringify([input.kind, input.sourceMode, input.maskContacts, pins, prepared.prompt, history])).digest('hex')
  return { digest, message, materials, history, materialChars }
}

// Scrub new assistant/tool payloads again on automatic follow-up requests.
// Tool argument values and provider errors can contain private text too.
export function scrubToolMessages(messages: AgentMessage[]): AgentMessage[] {
  return messages.map(message => {
    if (message.role === 'toolResult') return { ...message, content: message.content.map(part =>
      part.type === 'text' ? { type: 'text' as const, text: maskContacts(part.text) } : part) }
    if (message.role !== 'assistant') return message
    return { ...message, content: message.content.map(part => {
      if (part.type === 'text') return { ...part, text: maskContacts(part.text) }
      if (part.type === 'thinking') return { ...part, thinking: maskContacts(part.thinking) }
      const args = JSON.parse(JSON.stringify(part.arguments, (_, value) => typeof value === 'string' ? maskContacts(value) : value))
      return { ...part, arguments: args }
    }) }
  })
}
