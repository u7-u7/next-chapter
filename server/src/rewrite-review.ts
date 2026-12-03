import { createHash } from 'node:crypto'
import { AppError, notFound } from './errors.js'
import type { Task } from '../../shared/contracts.js'
import type { TaskRow, SourcePin } from './ai/types.js'
import type { RagClient } from './rag/client.js'

export interface RewriteProposal {
  format: 'structured' | 'markdown' | 'ambiguous'
  text: string | null
  notes: string[]
  reason: string | null
}
export interface RewriteReviewContext {
  taskId: string
  status: Task['status']
  resume: { id: string; title: string; versionId: string; textSha256: string; text: string }
  proposal: RewriteProposal
}
type ReviewTask = Pick<TaskRow, 'id' | 'owner' | 'kind' | 'status' | 'output' | 'input'>
type FrozenReader = Pick<RagClient, 'readVersionText'>
type TaskLoader = (owner: string, id: string) => Promise<ReviewTask>
const textLimit = 200_000
const section = /^(?:#{1,6}\s*)?(?:个人(?:简介|信息|技能)|专业技能|工作(?:经历|经验)|实习(?:经历|经验)|项目(?:经历|经验)|教育(?:背景|经历)|技能(?:清单|专长)?|自我评价|summary|profile|experience|work experience|professional experience|education|projects|skills)\s*[:：]?\s*$/gim
const explanatoryHeading = /^(?:#{1,6}\s*)?(?:修改说明|优化说明|修改建议|改进建议|优化建议|补充问题|待补充(?:信息|问题)|待确认(?:信息|事项)|注意事项|rewrite notes|improvement notes|suggestions)\s*[:：]?\s*$/im

function ambiguous(reason: string): RewriteProposal { return { format: 'ambiguous', text: null, notes: [], reason } }
function resumeText(value: string, strict: boolean): boolean {
  return value.trim().length > 0 && value.length <= textLimit && !/[\u0000-\u0008\u000b\u000c\u000e-\u001f]/.test(value)
    && [...value.matchAll(section)].length >= (strict ? 2 : 1) && !explanatoryHeading.test(value)
}
function structured(value: unknown): RewriteProposal | null {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null
  const object = value as Record<string, unknown>
  if (Object.keys(object).some(key => !['resumeMarkdown', 'notes'].includes(key)) || typeof object.resumeMarkdown !== 'string') return null
  const notes = object.notes ?? []
  if (!Array.isArray(notes) || notes.length > 100 || notes.some(note => typeof note !== 'string') || !resumeText(object.resumeMarkdown, false)) return null
  return { format: 'structured', text: object.resumeMarkdown, notes: notes as string[], reason: null }
}
/** Separate explicit resume content from model commentary. Unclear legacy output remains read-only. */
export function parseRewriteProposal(output: unknown): RewriteProposal {
  if (typeof output !== 'string' || !output.trim()) return ambiguous('模型没有返回可审阅的简历正文，请查看任务状态。')
  if (output.length > textLimit || /[\u0000-\u0008\u000b\u000c\u000e-\u001f]/.test(output)) return ambiguous('模型结果过长或含异常字符，未自动作为简历正文；可查看原始结果并手工核对。')
  const value = output.trim()
  try { const parsed = structured(JSON.parse(value)); return parsed ?? ambiguous('模型结构化结果不符合简历正文格式，未自动写入草稿。') }
  catch { /* Legacy Markdown is checked below, never interpreted as executable markup. */ }
  const fenced = [...value.matchAll(/^```(json|markdown|md)?[ \t]*\r?\n([\s\S]*?)\r?\n```[ \t]*$/gim)]
  if (fenced.length === 1) {
    const block = fenced[0], language = block[1]?.toLowerCase(), body = block[2]
    if (language === 'json') {
      try { return structured(JSON.parse(body)) ?? ambiguous('代码块中的 JSON 未包含可核对的简历正文。') }
      catch { return ambiguous('模型 JSON 无法解析，未自动写入草稿。') }
    }
    if (resumeText(body, true)) {
      const outside = (value.slice(0, block.index) + value.slice((block.index ?? 0) + block[0].length)).trim()
      return { format: 'markdown', text: body, notes: outside ? [outside] : [], reason: null }
    }
    return ambiguous('模型代码块没有明确的完整简历结构，请保留原文并手工核对。')
  }
  if (fenced.length || /^\s*[\[{]/.test(value) || /^(?:以下|下面|这是|我(?:已经|为你|建议)|here (?:is|are)|i (?:have|recommend))/i.test(value)) {
    return ambiguous('旧任务的正文与说明无法明确分开，未自动写入草稿；原始结果仍可只读查看。')
  }
  return resumeText(value, true) ? { format: 'markdown', text: output, notes: [], reason: null }
    : ambiguous('模型结果未明确区分简历正文与建议说明，未自动写入草稿。')
}

async function storedTask(owner: string, id: string): Promise<ReviewTask> {
  const { loadTask } = await import('./ai/repository.js')
  return loadTask(owner, id)
}
function pinnedResume(task: ReviewTask): SourcePin {
  const pins = task.input && Array.isArray(task.input.sourcePins) ? task.input.sourcePins.filter(pin => pin?.kind === 'resume') : []
  if (pins.length !== 1) throw new AppError(409, 'rewrite_source_unavailable', '该旧任务缺少唯一的冻结简历来源，不能用当前简历代替；请重新选择一份简历生成。')
  const pin = pins[0]
  if (!pin.id || !pin.versionId || typeof pin.textSha256 !== 'string' || !/^[a-f0-9]{64}$/.test(pin.textSha256) || !task.input.documentIds?.includes(pin.id)) {
    throw new AppError(409, 'rewrite_source_unavailable', '任务的冻结来源信息不完整，未用当前原文替代。')
  }
  return pin
}
export class RewriteReviewReader {
  constructor(private readonly load: TaskLoader = storedTask) {}
  async get(owner: string, taskId: string, rag: FrozenReader): Promise<RewriteReviewContext> {
    const task = await this.load(owner, taskId)
    if (task.owner !== owner || task.id !== taskId || task.kind !== 'rewrite') throw notFound()
    const pin = pinnedResume(task)
    const original = await rag.readVersionText(pin.id, 'resume', pin.versionId, pin.textSha256)
    if (original.document.id !== pin.id || original.document.kind !== 'resume' || original.versionId !== pin.versionId
      || original.document.versionId !== pin.versionId || typeof original.text !== 'string' || !original.text.trim()
      || createHash('sha256').update(original.text).digest('hex') !== pin.textSha256) {
      throw new AppError(409, 'rewrite_source_mismatch', '读取到的原文与任务冻结的版本或摘要不一致，未创建对比草稿。')
    }
    if (original.text.length > textLimit) throw new AppError(422, 'rewrite_source_too_large', '冻结原文超过本次比较上限，未截断或替换成当前简历。')
    // A long historical read can outlive a queued/running task. Publish the
    // current terminal state, but only while its immutable source pin agrees.
    const latest = await this.load(owner, taskId)
    if (latest.owner !== owner || latest.id !== taskId || latest.kind !== 'rewrite') throw notFound()
    const latestPin = pinnedResume(latest)
    if (latestPin.id !== pin.id || latestPin.versionId !== pin.versionId || latestPin.textSha256 !== pin.textSha256) {
      throw new AppError(409, 'rewrite_source_mismatch', '任务冻结来源发生变化，未创建对比草稿。')
    }
    return { taskId, status: latest.status, resume: { id: pin.id, title: pin.title, versionId: pin.versionId, textSha256: pin.textSha256, text: original.text },
      proposal: latest.status === 'succeeded' ? parseRewriteProposal(latest.output) : ambiguous('任务未成功完成，原文可核对，已有输出不能作为可批准的改写建议。') }
  }
}
const reader = new RewriteReviewReader()
export function getRewriteReview(owner: string, taskId: string, rag: FrozenReader): Promise<RewriteReviewContext> { return reader.get(owner, taskId, rag) }
