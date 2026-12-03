import { createHash, randomUUID } from 'node:crypto'
import type {
  RagDocument, RagDocumentKind, RagDocumentText, RagHit, RagJobInput,
  RagSearchResult, RagSelection, RagSession, RagUser,
} from './types.js'

type NativeObject = Record<string, unknown>
type RequestOptions = {
  method?: string
  json?: unknown
  form?: FormData
  anonymous?: boolean
}
interface DocumentState { document: RagDocument; text?: string; extractionRunId?: string; failure?: RagError }
const activeExtractions = new Set(['queued', 'running'])
const failedExtractions = new Set(['failed', 'cancelled', 'timed_out'])

export class RagError extends Error {
  constructor(message: string, readonly status: number, readonly code = 'rag_unavailable') {
    super(message)
    this.name = 'RagError'
  }
}


function jobOperationKey(operationKey: string, action = 'job-index'): string {
  // UUIDv5 in the URL namespace keeps native document/index operations independent and repeatable.
  const namespace = Buffer.from('6ba7b8119dad11d180b400c04fd430c8', 'hex')
  const bytes = createHash('sha1').update(namespace).update(`urn:next-chapter:${action}:${operationKey}`).digest().subarray(0, 16)
  bytes[6] = (bytes[6]! & 15) | 80; bytes[8] = (bytes[8]! & 63) | 128
  const hex = bytes.toString('hex')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}

function object(value: unknown): NativeObject {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) {
    throw new RagError('资料服务返回了无法读取的数据，请稍后重试。', 502, 'invalid_rag_response')
  }
  return value as NativeObject
}

function rows(value: unknown): NativeObject[] {
  if (!Array.isArray(value)) throw new RagError('资料列表暂时无法读取。', 502, 'invalid_rag_response')
  return value.map(object)
}

function text(value: unknown, fallback = ''): string {
  return typeof value === 'string' ? value : fallback
}

function number(value: unknown, fallback = 0): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback
}

function collection(kind: RagDocumentKind): string {
  if (kind !== 'resume' && kind !== 'job') throw new RagError('请选择简历或岗位资料。', 422, 'invalid_document_kind')
  return kind === 'resume' ? '/career/resumes' : '/career/jobs'
}

function identity(value: unknown, tenant: unknown): RagUser {
  const user = object(value)
  const workspace = object(tenant)
  const result = { id: text(user.id), tenantId: number(workspace.id), name: text(user.username), email: text(user.email) }
  if (!result.id || !result.tenantId) throw new RagError('当前账号没有有效的个人资料空间。', 403, 'missing_private_workspace')
  return result
}

function sourceFor(documentId: string, versionId: string, sources: NativeObject[]): NativeObject | undefined {
  return sources.find(source => {
    if (source.authority !== 'authorized' || !source.source) return false
    const basis = object(source.source)
    return basis.document_id === documentId && basis.version_id === versionId
  })
}

function normalizeDocument(record: NativeObject, sources: NativeObject[]): RagDocument {
  const kind = record.kind === 'resume' ? 'resume' : 'job'
  const versionId = text(record.current_version_id)
  const source = sourceFor(text(record.id), versionId, sources)
  return {
    id: text(record.id), kind, title: text(record.title), company: text(record.company),
    revision: number(record.revision), versionId, createdAt: text(record.created_at), updatedAt: text(record.updated_at),
    status: source?.index_state === 'published' && !source.search_blocked ? 'ready' : 'stored',
    ...(source ? { policyId: text(source.policy_id), generation: number(source.generation) } : {}),
  }
}

function extractionFailure(run: NativeObject): RagError {
  const code = run.error ? text(object(run.error).code) : ''
  const messages: Record<string, string> = {
    needs_ocr: '文件包含需要识别的图片文字，当前尚未启用 OCR。请上传文字版 PDF 或 DOCX。',
    invalid_file: '文件无法解析，请重新导出 PDF 或 DOCX 后上传。',
    empty_document: '文件中没有可提取的文字，请上传文字版 PDF 或 DOCX。',
    resource_limit: '文件超过了解析处理限制，请减少页数或重新导出后上传。',
    parser_unavailable: '文档解析服务暂不可用，请稍后重新上传。',
    queue_timeout: '解析任务未能及时开始，请稍后重新上传。',
    execution_timeout: '文档解析超时，请稍后重试或重新上传。',
    cancelled: '文档解析已取消，请重新上传以继续处理。',
    access_revoked: '资料访问权限已变化，请重新登录并核对资料。',
    source_changed: '资料版本已变化，请刷新后重新选择。',
  }
  const message = messages[code] ?? (run.status === 'timed_out' ? messages.execution_timeout : run.status === 'cancelled' ? messages.cancelled : '资料解析未完成，请检查文件是否包含可读取文字后重新上传。')
  return new RagError(message!, 409, 'source_not_extracted')
}

function assertUsableText(value: string): void {
  const visible = value.replace(/[\s\u200b-\u200d\u2060\ufeff]/gu, '')
  if (!visible.length) throw new RagError('文件中没有可读取的文字，请上传文字版 PDF 或 DOCX。', 422, 'source_text_empty')
  const invalid = value.match(/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f\ufffd]/gu)?.length ?? 0
  if (invalid >= 8 && invalid / Array.from(visible).length >= 0.02) {
    throw new RagError('提取出的文字包含大量异常字符，暂时不能用于 AI。请重新导出可复制文字的 PDF，或上传 DOCX。', 422, 'source_text_unreadable')
  }
}

/** Uses only the current user's native session. It never falls back to a site owner. */
export class RagClient {
  private readonly baseUrl: string

  constructor(baseUrl: string, private readonly token?: string) {
    const parsed = new URL(baseUrl)
    if (!['http:', 'https:'].includes(parsed.protocol) || parsed.username || parsed.password || parsed.search || parsed.hash) {
      throw new RagError('资料服务地址配置无效。', 503, 'invalid_rag_origin')
    }
    this.baseUrl = parsed.href.replace(/\/$/, '')
  }

  private async send(path: string, options: RequestOptions = {}): Promise<Response> {
    if (!options.anonymous && !this.token) throw new RagError('请先登录。', 401, 'login_required')
    const headers: Record<string, string> = {}
    if (!options.anonymous) headers.Authorization = `Bearer ${this.token}`
    if (options.json !== undefined) headers['Content-Type'] = 'application/json'
    try {
      return await fetch(`${this.baseUrl}/api/v1${path}`, {
        method: options.method ?? (options.json !== undefined || options.form ? 'POST' : 'GET'),
        headers, body: options.form ?? (options.json !== undefined ? JSON.stringify(options.json) : undefined),
        signal: AbortSignal.timeout(35_000), redirect: 'error', cache: 'no-store',
      })
    } catch (cause) {
      if (!(cause instanceof Error)) throw cause
      throw new RagError('资料服务暂时无法连接，请稍后重试。', 503, 'rag_connection_failed')
    }
  }

  private async request(path: string, options: RequestOptions = {}): Promise<NativeObject> {
    const response = await this.send(path, options)
    let payload: NativeObject
    try { payload = object(await response.json()) }
    catch (cause) {
      if (cause instanceof SyntaxError) throw new RagError('资料服务返回了无法读取的数据。', 502, 'invalid_rag_response')
      throw cause
    }
    if (!response.ok || payload.success === false) {
      const messages: Record<number, string> = { 401: '登录已过期，请重新登录。', 403: '当前账号无权访问这份资料。', 404: '这份资料已不存在或无权读取。', 409: '资料已变化，请刷新后重试。', 422: '资料格式或操作参数不符合要求。', 503: '资料检索服务尚未就绪，请稍后重试。' }
      throw new RagError(messages[response.status] ?? '资料操作未完成，请稍后重试。', response.status, 'rag_request_failed')
    }
    return payload
  }

  private async data(path: string, options: RequestOptions = {}): Promise<NativeObject> {
    return object((await this.request(path, options)).data)
  }

  async login(email: string, password: string): Promise<RagSession> {
    const result = await this.request('/auth/login', { anonymous: true, json: { email, password } })
    const token = text(result.token)
    if (!token) throw new RagError('登录未完成，请检查账号和密码。', 401, 'login_failed')
    return { token, refreshToken: text(result.refresh_token) || undefined, user: identity(result.user, result.active_tenant) }
  }

  async register(username: string, email: string, password: string): Promise<RagSession> {
    await this.request('/auth/register', { anonymous: true, json: { username, email, password } })
    return this.login(email, password)
  }

  async me(): Promise<RagUser> {
    const result = await this.data('/auth/me')
    return identity(result.user, result.tenant)
  }

  private async sources(): Promise<NativeObject[]> {
    const sources: NativeObject[] = []
    for (let offset = 0; offset < 200; offset += 20) {
      const page = await this.request(`/career/knowledge/sources?limit=20&offset=${offset}`)
      const current = rows(page.data)
      sources.push(...current)
      if (sources.length >= number(page.total) || current.length < 20) return sources
    }
    throw new RagError('资料索引数量超过当前可展示范围，请先整理资料。', 409, 'source_page_limit')
  }

  async listDocuments(kind: RagDocumentKind): Promise<RagDocument[]> {
    const [page, sources] = await Promise.all([this.request(`${collection(kind)}?limit=100&offset=0`), this.sources()])
    const records = rows(page.data)
    const documents: RagDocument[] = []
    // Bound state hydration: extraction runs, rather than immutable upload
    // metadata, own lifecycle status; no original text is returned in this list.
    for (let start = 0; start < records.length; start += 4) {
      const current = await Promise.all(records.slice(start, start + 4).map(record => this.documentState(record, sources)))
      documents.push(...current.map(state => state.document))
    }
    return documents
  }

  private async detail(id: string, kind: RagDocumentKind): Promise<NativeObject> {
    return this.data(`${collection(kind)}/${encodeURIComponent(id)}`)
  }

  async assertJobOwnership(id: string): Promise<void> {
    const record = object((await this.detail(id, 'job')).document)
    if (record.kind !== 'job' || text(record.id).toLowerCase() !== id.toLowerCase()) {
      throw new RagError('这份岗位已不存在或不在当前个人空间。', 404, 'job_not_found')
    }
  }

  async document(id: string, kind: RagDocumentKind): Promise<RagDocument> {
    const [detail, sources] = await Promise.all([this.detail(id, kind), this.sources()])
    return (await this.documentState(object(detail.document), sources, detail)).document
  }

  private async extractionRuns(id: string, versionId: string, kind: RagDocumentKind): Promise<NativeObject[]> {
    const page = await this.request(`${collection(kind)}/${encodeURIComponent(id)}/versions/${encodeURIComponent(versionId)}/extractions`)
    return rows(page.data)
  }

  private async outputText(runId: string): Promise<string> {
    const output = await this.data(`/career/extractions/${encodeURIComponent(runId)}/output`)
    const content = text(output.markdown)
    assertUsableText(content)
    return content
  }

  private async documentState(record: NativeObject, sources: NativeObject[], detail?: NativeObject): Promise<DocumentState> {
    let document = normalizeDocument(record, sources)
    if (document.kind === 'job') {
      const current = detail ?? await this.detail(document.id, document.kind)
      document = normalizeDocument(object(current.document), sources)
      const version = rows(current.versions).find(item => item.id === document.versionId)
      if (!version) throw new RagError('资料当前版本不可读取，请刷新。', 409, 'missing_source_version')
      if (version.source_kind === 'manual') return { document, text: text(version.extracted_text) }
      if (version.source_kind === 'file' && version.file_name) document = { ...document, fileName: text(version.file_name) }
    }
    const runs = await this.extractionRuns(document.id, document.versionId, document.kind)
    const active = runs.find(run => activeExtractions.has(text(run.status)))
    if (document.status !== 'ready' && active) return { document: { ...document, status: 'processing' } }
    const indexed = sourceFor(document.id, document.versionId, sources)
    const indexedRun = indexed?.source ? text(object(indexed.source).extraction_run_id) : ''
    const latest = runs[0]
    const successful = document.status === 'ready' && indexedRun ? runs.find(run => run.id === indexedRun && run.status === 'succeeded')
      : latest?.status === 'succeeded' ? latest : undefined
    if (successful) {
      try {
        const content = await this.outputText(text(successful.id))
        return { document, text: content, extractionRunId: text(successful.id) }
      } catch (failure) {
        if (!(failure instanceof RagError) || !['source_text_empty', 'source_text_unreadable'].includes(failure.code)) throw failure
        return { document: { ...document, status: 'failed', error: failure.message }, failure }
      }
    }
    const failed = latest && failedExtractions.has(text(latest.status)) ? latest : undefined
    if (failed) {
      const failure = extractionFailure(failed)
      return { document: { ...document, status: 'failed', error: failure.message }, failure }
    }
    if (active) return { document: { ...document, status: 'processing' } }
    if (document.status === 'ready' || runs.some(run => !activeExtractions.has(text(run.status)) && !failedExtractions.has(text(run.status)))) {
      throw new RagError('资料服务返回了无法核对的解析状态，请稍后重试。', 502, 'invalid_rag_response')
    }
    return { document }
  }

  async readText(id: string, kind: RagDocumentKind): Promise<RagDocumentText> {
    const detail = await this.detail(id, kind)
    const state = await this.documentState(object(detail.document), await this.sources(), detail)
    if (state.failure) throw state.failure
    if (state.text === undefined) throw new RagError('这份资料尚未解析成功，请重新上传清晰的 PDF 或 DOCX。', 409, 'source_not_extracted')
    assertUsableText(state.text)
    return { document: state.document, text: state.text, versionId: state.document.versionId, ...(state.extractionRunId ? { extractionRunId: state.extractionRunId } : {}) }
  }

  private async parse(document: RagDocument, key: string = randomUUID()): Promise<string> {
    const path = `${collection(document.kind)}/${encodeURIComponent(document.id)}/versions/${encodeURIComponent(document.versionId)}/extractions`
    const run = await this.data(path, { json: { idempotency_key: key } })
    const runId = text(run.id)
    for (let attempt = 0; attempt < 100; attempt += 1) {
      const current = await this.data(`/career/extractions/${encodeURIComponent(runId)}`)
      if (current.status === 'succeeded') { await this.outputText(runId); return runId }
      if (failedExtractions.has(text(current.status))) throw extractionFailure(current)
      if (!activeExtractions.has(text(current.status))) throw new RagError('资料服务返回了无法核对的解析状态，请稍后重试。', 502, 'invalid_rag_response')
      await new Promise(resolve => setTimeout(resolve, 500))
    }
    throw new RagError('解析仍在进行，请稍后刷新资料。', 504, 'extraction_pending')
  }

  private async publish(document: RagDocument, extractionRunId?: string, idempotencyKey: string = randomUUID()): Promise<RagDocument> {
    await this.data('/career/knowledge/sources', { json: {
      document_kind: document.kind, document_id: document.id, version_id: document.versionId,
      ...(extractionRunId ? { extraction_run_id: extractionRunId } : {}),
      explicit_confirm: true, idempotency_key: idempotencyKey,
    } })
    const deadline = Date.now() + 10000
    for (let attempt = 0; attempt < 20; attempt++) {
      const current = await this.document(document.id, document.kind)
      if (current.status === 'ready') return current
      if (current.status === 'failed' || Date.now() >= deadline) break
      // Publication may enqueue indexing; only read its durable state, never publish it again.
      await new Promise(resolve => setTimeout(resolve, 250))
    }
    throw new RagError('原件已保存，但个人检索索引尚未就绪。', 503, 'index_not_ready')
  }

  async uploadResume(file: Blob, title: string, filename = 'resume.pdf'): Promise<RagDocument> {
    if (file.size > 10 * 1024 * 1024 || !/\.(pdf|docx)$/i.test(filename)) {
      throw new RagError('请上传不超过 10 MB 的 PDF 或 DOCX 简历。', 422, 'invalid_resume_file')
    }
    const form = new FormData()
    form.set('title', title)
    form.set('idempotency_key', randomUUID())
    form.set('file', file, filename)
    const mutation = await this.data('/career/resumes', { form })
    const document = normalizeDocument(object(mutation.document), [])
    return this.indexFile(document)
  }

  private async indexFile(document: RagDocument, requestKey?: string): Promise<RagDocument> {
    try {
      if (requestKey) {
        const existing = await this.document(document.id, document.kind)
        if (existing.status === 'ready') return existing
      }
      const runId = await this.parse(document, requestKey ? jobOperationKey(requestKey, 'job-file-parse') : undefined)
      return await this.publish(document, runId, requestKey ? jobOperationKey(requestKey) : undefined)
    } catch (cause) {
      if (!(cause instanceof RagError)) throw cause
      return { ...document, status: cause.code === 'extraction_pending' ? 'processing' : 'failed', error: cause.message }
    }
  }

  async uploadJobFile(file: Blob, title: string, company: string, filename: string, requestKey: string): Promise<RagDocument> {
    if (!file.size || file.size > 10 * 1024 * 1024 || !/\.(pdf|docx)$/i.test(filename)) {
      throw new RagError('请选择不超过 10 MiB 的 PDF 或 DOCX 岗位文件。', 422, 'invalid_job_file')
    }
    const form = new FormData()
    form.set('title', title)
    form.set('company', company)
    form.set('idempotency_key', requestKey)
    form.set('file', file, filename)
    const mutation = await this.data('/career/jobs/files', { form })
    return this.indexFile({ ...normalizeDocument(object(mutation.document), []), fileName: filename }, requestKey)
  }

  async downloadJobFile(id: string) {
    const detail = await this.detail(id, 'job')
    const versionId = text(object(detail.document).current_version_id)
    const version = rows(detail.versions).find(item => item.id === versionId && item.source_kind === 'file')
    if (!version) throw new RagError('这份目标岗位没有可下载的附件。', 404, 'job_file_missing')
    const filename = text(version.file_name), expectedSize = number(version.byte_size)
    if (!Number.isSafeInteger(expectedSize) || expectedSize <= 0 || expectedSize > 10 * 1024 * 1024 || !/\.(pdf|docx)$/i.test(filename)) throw new RagError('岗位文件信息不完整。', 502, 'invalid_job_file')
    const response = await this.send(`/career/jobs/${encodeURIComponent(id)}/versions/${encodeURIComponent(versionId)}/download`)
    if (!response.ok || !response.body) {
      await response.body?.cancel()
      throw new RagError('岗位附件暂时无法读取。', response.ok ? 502 : response.status, 'job_file_unavailable')
    }
    const reader = response.body.getReader(), chunks: Uint8Array[] = []
    let length = 0
    try {
      for (;;) {
        const { done, value } = await reader.read()
        if (done) break
        length += value.length
        if (length > expectedSize) { await reader.cancel(); break }
        chunks.push(value)
      }
    } catch {
      throw new RagError('岗位附件读取中断，请重试。', 502, 'job_file_interrupted')
    } finally { reader.releaseLock() }
    if (length !== expectedSize) throw new RagError('岗位文件大小与原件不一致。', 502, 'invalid_job_file')
    const data = Buffer.concat(chunks)
    if (createHash('sha256').update(data).digest('hex') !== version.sha256) throw new RagError('岗位文件校验未通过。', 502, 'invalid_job_file')
    return { data, filename, mime: /\.pdf$/i.test(filename) ? 'application/pdf' : 'application/vnd.openxmlformats-officedocument.wordprocessingml.document' }
  }

  async createJob(input: RagJobInput, idempotencyKey?: string): Promise<RagDocument> {
    const mutation = await this.data('/career/jobs', { json: {
      title: input.title, text: input.text, company: input.company ?? '', location: '', idempotency_key: idempotencyKey ?? randomUUID(),
    } })
    const document = normalizeDocument(object(mutation.document), [])
    try {
      if (idempotencyKey) {
        const existing = await this.document(document.id, 'job')
        if (existing.status === 'ready') return existing
      }
      return await this.publish(document, undefined, idempotencyKey ? jobOperationKey(idempotencyKey) : undefined)
    }
    catch (cause) {
      if (!(cause instanceof RagError)) throw cause
      return { ...document, status: 'failed', error: cause.message }
    }
  }

  async deleteDocument(id: string, kind: RagDocumentKind): Promise<void> {
    const current = await this.document(id, kind)
    if (current.policyId && current.generation) {
      await this.data(`/career/knowledge/sources/${encodeURIComponent(current.policyId)}?expected_generation=${current.generation}`, { method: 'DELETE' })
    }
    await this.request(`${collection(kind)}/${encodeURIComponent(id)}?expected_revision=${current.revision}`, { method: 'DELETE' })
  }

  async search(query: string, selections: RagSelection[] = []): Promise<RagSearchResult> {
    if (!selections.length) return { query, selections: [], hits: [] }
    if (selections.length > 20 || !query.trim()) throw new RagError('请选择至多 20 份资料并填写检索内容。', 422, 'invalid_search')
    const sources = await this.sources()
    const byPolicy = new Map(sources.map(source => [text(source.policy_id), source]))
    for (const selection of selections) {
      const source = byPolicy.get(selection.policyId)
      if (!source || source.authority !== 'authorized' || source.index_state !== 'published' || source.generation !== selection.generation) {
        throw new RagError('选中的资料已变化或不可检索，请重新选择。', 409, 'stale_search_selection')
      }
      const basis = source.source ? object(source.source) : undefined
      const runId = basis ? text(basis.extraction_run_id) : ''
      if (runId) await this.outputText(runId)
    }
    const response = await this.request('/career/knowledge/search', { json: {
      query, top_k: 8, selections: selections.map(s => ({ policy_id: s.policyId, generation: s.generation })),
    } })
    const hits = rows(response.data).map(hit => normalizeHit(hit, byPolicy))
    return { query, selections, hits }
  }
}

function normalizeHit(hit: NativeObject, sources: Map<string, NativeObject>): RagHit {
  const policyId = text(hit.policy_id)
  const basis = object(hit.source)
  const evidence = object(hit.evidence)
  const start = number(evidence.start)
  const end = number(evidence.end)
  return {
    id: `${policyId}:${start}:${end}`, documentId: text(basis.document_id),
    title: text(sources.get(policyId)?.title, '个人资料'), text: text(evidence.quote), score: number(hit.score),
    source: { policyId, generation: number(hit.generation), versionId: text(basis.version_id), start, end, basis, evidence },
  }
}
