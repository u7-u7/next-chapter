import type { CareerDocumentKind, CareerDocumentVersion, CareerExtractionOutput, CareerExtractionRun, CareerExtractionStatus, CareerSourceBlock } from '../../types/career'

export const extractionLabels: Record<CareerExtractionStatus, string> = { queued: '排队中', running: '解析中', succeeded: '文本解析完成', failed: '解析失败', cancelled: '已取消', timed_out: '已超时' }
export const extractionActive = (status: CareerExtractionStatus) => status === 'queued' || status === 'running'
export const extractionRetryable = (run: CareerExtractionRun) => ['failed', 'cancelled', 'timed_out'].includes(run.status) && run.attempt < 5 && (run.error?.retryable === true)
const messages: Record<string, string> = {
  parser_unavailable: '解析服务不可用，请检查已配置的自托管解析服务后再试。',
  invalid_file: '原文件无法读取或不符合解析要求，可能已加密、损坏或格式不受支持。请确认原件可读取后再新增版本；当前不提供解密或替代内容。',
  resource_limit: '文件或输出超出解析资源限制，未发布不完整结果。',
  needs_ocr: '原件含扫描或无法提取的页面，需要受控 OCR；当前不把部分文本当成完整解析。',
  ocr_unreadable: '本地 OCR 未能读清全部扫描页。请换用清晰扫描件或带文本层的 PDF 再新增版本。',
  empty_document: '未获得可用文本，请核对原文件。',
  parser_failure: '原生解析器执行失败，未发布成功结果。',
  queue_timeout: '任务排队超时，请核对工作进程后再试。',
  execution_timeout: '解析超出执行时限，迟到结果不会作为本次成功结果发布。',
  access_revoked: '来源访问权限已失效，任务不能继续。',
  cancelled: '取消已记录；迟到结果不会发布。远端进程实际终止取决于解析服务。',
  source_changed: '来源版本或校验值发生变化，任务已停止，请重新核对来源。',
}
export function extractionRunError(code?: string | null) {
  const message = code && Object.hasOwn(messages, code) ? messages[code] : undefined
  return typeof message === 'string' ? message : '解析尚未成功；请核对任务状态后重试或检查服务。'
}
export function extractionRequestError(error: unknown, writing = false) {
  const value = error as { status?: number; $httpStatus?: number; error?: { code?: number; details?: { reason?: string } } } | null
  const status = value?.status ?? value?.$httpStatus
  if (value?.error?.details?.reason === 'extraction_capacity_exceeded') return '已达到解析任务容量限制：每个账号最多 2 个活动任务、1000 个保留任务，派生输出合计 100 MiB。请先完成或取消活动任务，并按服务端保留策略清理不再需要的来源。'
  if (status === 409 || value?.error?.code === 1005) return '任务状态或请求发生冲突。请刷新历史核对：同一原件与解析器版本仅允许一条初始任务链，最多 5 次尝试；已成功任务不能重新执行。'
  if (status === 404 || value?.error?.code === 1003) return '任务或来源不存在，或已不可访问。请重新选择有权访问的原件。'
  if (status === 403 || value?.error?.code === 1002) return '当前账号没有此工作空间或私有来源的访问权限。'
  if (status === 401 || value?.error?.code === 1001) return '登录状态已失效，请重新登录。'
  if (status === 400 || value?.error?.code === 1010) return '请求不符合解析任务约定，请重新选择来源并核对。'
  if (status === 503 || value?.error?.code === 1008) return '解析服务或任务队列暂不可用，请刷新能力状态；不会回退成模拟成功。'
  return writing ? '尚未确认请求结果。请先刷新历史核对，或使用原按钮安全重试；未改变的请求会沿用同一标识。' : '任务状态读取失败，自动轮询已暂停。请检查连接后手动刷新。'
}
export function runMatchesSource(run: CareerExtractionRun, documentId: string, version: CareerDocumentVersion | null, kind: CareerDocumentKind = 'resume') {
  return !!version && version.source_kind === 'file' && version.document_id === documentId && run.document_kind === kind && run.document_id === documentId && run.version_id === version.id && run.source_sha256 === version.sha256 && Object.hasOwn(extractionLabels, run.status)
}
export function validateExtractionOutput(value: CareerExtractionOutput, sourceHash: string): boolean {
  if (!value || typeof value.markdown !== 'string' || new TextEncoder().encode(value.markdown).length > 1024 * 1024 || !Array.isArray(value.source_blocks) || value.source_blocks.length > 10000) return false
  const length = Array.from(value.markdown).length
  return value.source_blocks.every(block => {
    if (!block || !Number.isInteger(block.start) || !Number.isInteger(block.end) || block.start < 0 || block.end <= block.start || block.end > length || !block.locator || typeof block.locator.type !== 'string') return false
    if (block.locator.source_hash && block.locator.source_hash !== sourceHash) return false
    if (block.locator.page !== undefined && (!Number.isInteger(block.locator.page) || block.locator.page < 1)) return false
    if (block.locator.block !== undefined && (!Number.isInteger(block.locator.block) || block.locator.block < 1)) return false
    if (block.locator.bbox !== undefined && (!Array.isArray(block.locator.bbox) || block.locator.bbox.length !== 4 || block.locator.bbox.some(n => !Number.isFinite(n) || n < 0 || n > 1))) return false
    return true
  })
}
export function extractionLocator(block: CareerSourceBlock) {
  const locator = block.locator
  const position = locator.type === 'pdf' && locator.page ? `PDF 第 ${locator.page} 页` : locator.type === 'docx' && locator.block ? `DOCX 第 ${locator.block} 个正文块` : locator.type === 'text' && Number.isInteger(locator.start) && Number.isInteger(locator.end) ? `原文字符 [${locator.start}, ${locator.end})` : '原文件位置未知'
  return `${position}${locator.partial ? ' · 部分对齐' : ''}${!locator.mapping ? ' · 对齐方式未标注' : ''}`
}
export function evidenceSegments(runes: string[], block: Pick<CareerSourceBlock, 'start' | 'end'> | null) {
  if (!block) return { before: runes.join(''), selected: '', after: '' }
  return { before: runes.slice(0, block.start).join(''), selected: runes.slice(block.start, block.end).join(''), after: runes.slice(block.end).join('') }
}
/** No interval overlap: the caller schedules only after its current request settles. */
export function extractionPoll() {
  let timer: ReturnType<typeof setTimeout> | undefined
  return {
    schedule(callback: () => void, delay = 2000) { if (timer !== undefined) clearTimeout(timer); timer = setTimeout(() => { timer = undefined; callback() }, delay) },
    stop() { if (timer !== undefined) clearTimeout(timer); timer = undefined },
  }
}
