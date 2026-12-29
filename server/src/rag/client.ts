import { createHash, randomUUID } from 'node:crypto'
import type {
  RagDocument, RagDocumentKind, RagDocumentText, RagHit, RagJobInput,
  RagSearchMode, RagSearchResult, RagSelection, RagSession, RagUser, RagVersionWrite,
} from './types.js'
import type { DocumentVersion, DocumentExtraction } from '../../../shared/document-versions.js'
import { correctedTextDocx } from './manual-docx.js'

type NativeObject = Record<string, unknown>
type RequestOptions = {
  timeoutMs?: number
  method?: string
  json?: unknown
  form?: FormData
  anonymous?: boolean
  searchMode?: RagSearchMode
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
    needs_ocr: '当前解析器无法完成 OCR，请上传清晰的扫描件或文字版 PDF 或 DOCX。',
    ocr_unreadable: '本机 OCR 未识别出可靠文字，请上传更清晰的扫描件或文字版 PDF 或 DOCX。',
    invalid_file: '文件无法解析，请重新导出 PDF 或 DOCX 后上传。',
    empty_document: '文件中没有可提取的文字，请上传文字版 PDF 或 DOCX。',
    resource_limit: '文件超过了解析处理限制，请减少页数或重新导出后上传。',
    parser_unavailable: '文档解析服务暂不可用，原件已保留，请稍后重试处理。',
    lease_check_timeout: '核对资料访问权限时超时，原件已保留，请稍后重试处理。',
    parser_failure: '原件已保存，解析未完成。请重试处理，或校正为新版本。',
    queue_timeout: '解析任务未能及时开始，请稍后重新上传。',
    execution_timeout: '文档解析超时，原件已保留。请稍后点击「重试处理 / 索引」，无需重新上传。',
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
    if (options.searchMode) headers['X-Career-Search-Mode'] = options.searchMode
    if (options.json !== undefined) headers['Content-Type'] = 'application/json'
    try {
      return await fetch(`${this.baseUrl}/api/v1${path}`, {
        method: options.method ?? (options.json !== undefined || options.form ? 'POST' : 'GET'),
        headers, body: options.form ?? (options.json !== undefined ? JSON.stringify(options.json) : undefined),
        signal: AbortSignal.timeout(options.timeoutMs ?? 35_000), redirect: 'error', cache: 'no-store',
      })
    } catch (cause) {
      if (!(cause instanceof Error)) throw cause
      throw new RagError('资料服务暂时无法连接，请稍后重试。', 503, 'rag_connection_failed')
    }
  }

  private async request(path: string, options: RequestOptions = {}): Promise<NativeObject> {
    const response = await this.send(path, options)
    if (options.form && [400, 413].includes(response.status)) {
      await response.body?.cancel()
      throw new RagError('原件未通过文件检查。请核对文件格式和大小，移除过大的嵌入内容，或另存为 PDF 后重试。', 422, 'invalid_document_file')
    }
    return this.parseResponse(path, response)
  }

  private async parseResponse(path: string, response: Response): Promise<NativeObject> {
    let payload: NativeObject
    try { payload = object(await response.json()) }
    catch (cause) {
      if (cause instanceof SyntaxError) throw new RagError('资料服务返回了无法读取的数据。', 502, 'invalid_rag_response')
      throw cause
    }
    if (!response.ok || payload.success === false) {
      if (path === '/auth/login' && response.status === 401) throw new RagError('邮箱或密码不正确，请核对后重新登录。', 401, 'login_failed')
      if (path === '/auth/register' && response.status === 400) {
        const reason = typeof payload.error === 'object' && payload.error !== null ? text((payload.error as NativeObject).message) : ''
        if (reason === 'user with this username already exists') throw new RagError('这个用户名已经有人使用，请换一个用户名。', 409, 'username_taken')
        if (reason === 'user with this email already exists') throw new RagError('这个邮箱已经注册，请使用原账号登录。', 409, 'email_registered')
        throw new RagError('请核对用户名、邮箱和密码后重新注册。', 400, 'registration_failed')
      }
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

  async logout(): Promise<void> {
    // Revocation is best effort. Older services may not implement logout or return JSON.
    try {
      const response = await this.send('/auth/logout', { method: 'POST', timeoutMs: 3000 })
      await response.body?.cancel()
      if (!response.ok && ![401, 403, 404].includes(response.status)) console.warn('资料服务未能注销会话。')
    } catch { /* Local logout must still complete when the service is offline. */ }
  }

  async me(): Promise<RagUser> {
    const result = await this.data('/auth/me')
    return identity(result.user, result.tenant)
  }

  private async all(path: string, limit = 100): Promise<NativeObject[]> {
    const result: NativeObject[] = [], seen = new Set<string>()
    let total: number | undefined
    for (let offset = 0; offset <= 10000;) {
      const page = await this.request(`${path}?limit=${limit}&offset=${offset}`), current = rows(page.data)
      const expected = typeof page.total === 'number' ? number(page.total) : undefined
      if (total !== undefined && expected !== undefined && total !== expected) throw new RagError('资料列表正在变化，请刷新后重新读取。', 409, 'document_list_changed')
      total = expected ?? total
      for (const item of current) {
        const id = text(item.policy_id) || text(item.id)
        if (!id || seen.has(id)) throw new RagError('资料列表返回了重复或无效的记录，请刷新。', 502, 'invalid_rag_response')
        seen.add(id); result.push(item)
      }
      offset += current.length
      if (total !== undefined && result.length === total || total === undefined && current.length < limit) return result
      if (!current.length || result.length > (total ?? Infinity)) throw new RagError('资料列表未完整读取，请刷新后重试。', 409, 'document_list_changed')
    }
    throw new RagError('资料数量超出当前安全读取范围，本次没有返回部分列表。', 409, 'source_page_limit')
  }
  private sources(): Promise<NativeObject[]> { return this.all('/career/knowledge/sources', 20) }
  async countDocuments(kind: RagDocumentKind): Promise<number> {
    const page = await this.request(`${collection(kind)}?limit=1&offset=0`)
    if (typeof page.total === 'number' && Number.isSafeInteger(page.total) && page.total >= rows(page.data).length) return page.total
    return (await this.all(collection(kind))).length
  }

  // Fetch metadata once per operation. Never reuse permissions between requests.
  private async selection(ids?: string[], excluded?: Set<string>) {
    const [resumes, jobs, sources] = await Promise.all([this.all(collection('resume')), this.all(collection('job')), this.sources()])
    const wanted = ids && new Set(ids)
    const available = new Map<string, NativeObject>()
    for (const source of sources) {
      if (!source.source || source.authority !== 'authorized') continue
      const basis = object(source.source)
      available.set(JSON.stringify([basis.document_id,basis.version_id]), source)
    }
    const documents = [...resumes, ...jobs].filter(record => !excluded?.has(text(record.id)) && (!wanted || wanted.has(text(record.id)))).map(record => {
      const source = available.get(JSON.stringify([record.id,record.current_version_id]))
      return normalizeDocument(record, source ? [source] : [])
    })
    if (wanted && documents.length !== wanted.size) throw new RagError('所选资料已不存在或无权读取。', 404, 'source_not_found')
    return { documents, sources }
  }

  async selectedDocuments(ids: string[]): Promise<RagDocument[]> {
    if (!ids.length) return []
    return (await this.selection(ids)).documents
  }

  async searchDocuments(query: string, ids?: string[], excluded?: Set<string>, mode: RagSearchMode = 'hybrid'): Promise<RagSearchResult> {
    const { documents, sources } = await this.selection(ids, excluded)
    const selected = documents.filter(d => d.status === 'ready' && d.policyId && d.generation)
    if (ids && selected.length !== documents.length) throw new RagError('选中资料未就绪，请刷新。', 409, 'source_not_ready')
    const selections = selected.map(d => ({ policyId: d.policyId!, generation: d.generation! }))
    const unique = new Map<string,RagHit>()
    let actual: RagSearchMode | undefined
    for (let i = 0; i < selections.length; i += 20) {
      const result = await this.search(query, selections.slice(i,i+20), sources, 20, mode)
      // A rolling upgrade could route batches to different scoring engines.
      if (actual && result.mode !== actual) throw new RagError('检索服务正在更新，请稍后重新检索。', 503, 'search_mode_changed')
      actual = result.mode
      for (const hit of result.hits) {
        const previous = unique.get(hit.id)
        if (!previous || previous.score < hit.score) unique.set(hit.id,hit)
      }
    }
    return { mode: actual ?? mode, query, selections, hits: [...unique.values()].sort((a,b) => b.score-a.score || a.id.localeCompare(b.id)).slice(0,20) }
  }

  async listDocuments(kind: RagDocumentKind): Promise<RagDocument[]> {
    const [records, sources] = await Promise.all([this.all(collection(kind)), this.sources()])
    const documents: RagDocument[] = []
    // Bound state hydration: extraction runs, rather than immutable upload
    // metadata, own lifecycle status; no original text is returned in this list.
    for (let start = 0; start < records.length; start += 4) {
      const current = await Promise.all(records.slice(start, start + 4).map(record => {
        // Published text jobs have no extraction run or original file to hydrate.
        const source = sourceFor(text(record.id), text(record.current_version_id), sources)
        if (kind === 'job' && source?.index_state === 'published' && !source.search_blocked &&
            source.source && !object(source.source).extraction_run_id) return { document: normalizeDocument(record, [source]) }
        return this.documentState(record, sources)
      }))
      documents.push(...current.map(state => state.document))
    }
    return documents
  }

  private async detail(id: string, kind: RagDocumentKind): Promise<NativeObject> {
    return this.data(`${collection(kind)}/${encodeURIComponent(id)}`)
  }

  async assertJobOwnership(id: string): Promise<void> {
    return this.assertDocumentOwnership(id, 'job')
  }
  async assertResumeOwnership(id: string): Promise<void> { return this.assertDocumentOwnership(id, 'resume') }
  async assertDocumentOwnership(id: string, kind: RagDocumentKind): Promise<void> {
    await this.documentRevision(id,kind)
  }
  async documentRevision(id: string, kind: RagDocumentKind): Promise<number> {
    const record = object((await this.detail(id, kind)).document)
    if (record.kind !== kind || text(record.id).toLowerCase() !== id.toLowerCase()) {
      throw new RagError('这份资料已不存在或不在当前个人空间。', 404, 'job_not_found')
    }
    return number(record.revision)
  }

  async document(id: string, kind: RagDocumentKind): Promise<RagDocument> {
    const [detail, sources] = await Promise.all([this.detail(id, kind), this.sources()])
    return (await this.documentState(object(detail.document), sources, detail)).document
  }

  private version(detail: NativeObject, id: string, kind: RagDocumentKind, versionId: string): NativeObject {
    const record = object(detail.document)
    if (record.kind !== kind || text(record.id).toLowerCase() !== id.toLowerCase()) throw new RagError('这份资料已不存在或无权读取。', 404, 'document_not_found')
    const version = rows(detail.versions).find(item => text(item.id).toLowerCase() === versionId.toLowerCase())
    if (!version || version.document_id && text(version.document_id).toLowerCase() !== id.toLowerCase()) throw new RagError('这个历史版本已不存在或无权读取。', 404, 'version_not_found')
    if (!['file', 'manual'].includes(text(version.source_kind))) throw new RagError('这个版本的原件类型无法核对。', 502, 'invalid_rag_response')
    return version
  }

  async versions(id: string, kind: RagDocumentKind): Promise<{ document: RagDocument; versions: DocumentVersion[] }> {
    const detail = await this.detail(id, kind)
    const record = object(detail.document), current = text(record.current_version_id)
    const currentVersion = this.version(detail, id, kind, current)
    // Version metadata/download remains available independently of index readiness and extraction output reads.
    const document = { ...normalizeDocument(record, []), ...(currentVersion.file_name ? { fileName: text(currentVersion.file_name) } : {}) }
    const versions: DocumentVersion[] = []
    const entries = rows(detail.versions).sort((a, b) => number(b.version_number) - number(a.version_number))
    for (let offset = 0; offset < entries.length; offset += 4) {
      versions.push(...await Promise.all(entries.slice(offset, offset + 4).map(async entry => {
        const version = this.version(detail, id, kind, text(entry.id))
        const runs = version.source_kind === 'file' ? await this.extractionRuns(id, text(version.id), kind) : []
        return { id: text(version.id), number: number(version.version_number), title: text(version.title), sourceKind: version.source_kind === 'manual' ? 'manual' as const : 'file' as const,
          fileName: text(version.file_name), mediaType: text(version.media_type), byteSize: number(version.byte_size), sha256: text(version.sha256), createdAt: text(version.created_at),
          isCurrent: text(version.id) === current, extraction: runs[0] ? extractionView(runs[0]) : null }
      })))
    }
    return { document, versions }
  }

  async readVersionText(id: string, kind: RagDocumentKind, versionId: string, expectedTextSha256?: string): Promise<RagDocumentText> {
    if (expectedTextSha256 && !/^[a-f0-9]{64}$/i.test(expectedTextSha256)) throw new RagError('历史文字校验值无效。', 422, 'invalid_text_sha256')
    const detail = await this.detail(id, kind), version = this.version(detail, id, kind, versionId)
    const document = { ...normalizeDocument(object(detail.document), []), versionId: text(version.id), title: text(version.title), fileName: text(version.file_name) }
    const matches = (content: string) => !expectedTextSha256 || createHash('sha256').update(content).digest('hex') === expectedTextSha256.toLowerCase()
    if (version.source_kind === 'manual') {
      const content = text(version.extracted_text); assertUsableText(content)
      if (!matches(content)) throw new RagError('历史版本文字与当时冻结的内容不一致。', 409, 'historical_text_mismatch')
      return { document, text: content, versionId: text(version.id) }
    }
    const runs = await this.extractionRuns(id, text(version.id), kind)
    const proven = runs.filter(run => run.status === 'succeeded' && text(run.version_id).toLowerCase() === text(version.id).toLowerCase() && text(run.document_id).toLowerCase() === id.toLowerCase() && text(run.source_sha256).toLowerCase() === text(version.sha256).toLowerCase())
    let found: { content: string; runId: string } | undefined
    for (const run of proven) {
      let content: string
      try { content = await this.outputText(text(run.id)) }
      catch (error) { if (error instanceof RagError && ['source_text_empty', 'source_text_unreadable'].includes(error.code)) continue; throw error }
      if (!matches(content)) continue
      if (found && found.content !== content) throw new RagError('该历史版本存在不同的提取结果，请通过对应任务核对当时冻结的内容。', 409, 'historical_text_ambiguous')
      found = { content, runId: text(run.id) }
      if (expectedTextSha256) break
    }
    if (!found) throw new RagError('无法核对这个版本的成功提取文字，当前版本不会代替历史原文。', 409, 'historical_text_unavailable')
    return { document, text: found.content, versionId: text(version.id), extractionRunId: found.runId }
  }

  async downloadVersion(id: string, kind: RagDocumentKind, versionId: string): Promise<{ data: Buffer; filename: string; mime: string }> {
    const detail = await this.detail(id, kind), version = this.version(detail, id, kind, versionId), expectedSize = number(version.byte_size)
    if (!expectedSize || expectedSize > 10 * 1024 * 1024 || !/^[a-f0-9]{64}$/i.test(text(version.sha256))) throw new RagError('原件信息不完整，未开始下载。', 502, 'invalid_document_file')
    if (version.source_kind === 'manual') {
      if (typeof version.extracted_text !== 'string') throw new RagError('历史原文不可核对，未开始下载。', 502, 'invalid_document_file')
      const data = Buffer.from(version.extracted_text, 'utf8')
      if (data.length !== expectedSize || createHash('sha256').update(data).digest('hex') !== text(version.sha256).toLowerCase()) throw new RagError('原件内容校验未通过。', 502, 'invalid_document_file')
      return { data, filename: `${text(version.title, kind)}-v${number(version.version_number)}.txt`, mime: 'text/plain; charset=utf-8' }
    }
    const response = await this.send(`${collection(kind)}/${encodeURIComponent(id)}/versions/${encodeURIComponent(versionId)}/download`)
    if (!response.ok || !response.body) { await response.body?.cancel(); throw new RagError('该历史原件不可下载或无权读取。', response.ok ? 502 : response.status, 'document_download_failed') }
    const reader = response.body.getReader(), chunks: Uint8Array[] = []; let size = 0
    for (;;) {
      const value = await reader.read(); if (value.done) break
      size += value.value.length
      if (size > expectedSize) { await reader.cancel(); throw new RagError('原件大小校验未通过。', 502, 'invalid_document_file') }
      chunks.push(value.value)
    }
    const data = Buffer.concat(chunks)
    if (size !== expectedSize || createHash('sha256').update(data).digest('hex') !== text(version.sha256).toLowerCase()) throw new RagError('原件内容校验未通过。', 502, 'invalid_document_file')
    return { data, filename: text(version.file_name) || `${text(version.title, kind)}-v${number(version.version_number)}.txt`, mime: text(version.media_type, 'application/octet-stream') }
  }

  async uploadVersion(id: string, kind: RagDocumentKind, file: Blob, filename: string, input: RagVersionWrite): Promise<RagDocument> {
    if (!file.size || file.size > 10 * 1024 * 1024 || !/\.(pdf|docx)$/i.test(filename)) throw new RagError('请选择不超过 10 MiB 的 PDF 或 DOCX。', 422, 'invalid_document_file')
    const form = new FormData(); form.set('file', file, filename); form.set('title', input.title); form.set('idempotency_key', input.requestKey); form.set('expected_revision', String(input.expectedRevision))
    if (kind === 'job') form.set('company', input.company ?? '')
    const mutation = await this.data(`${collection(kind)}/${encodeURIComponent(id)}/${kind === 'resume' ? 'versions' : 'file-versions'}`, { form })
    return this.indexMutation(mutation, input.requestKey)
  }

  async textVersion(id: string, kind: RagDocumentKind, content: string, input: RagVersionWrite): Promise<RagDocument> {
    assertUsableText(content)
    if (kind === 'resume') return this.uploadVersion(id, kind, new Blob([correctedTextDocx(content)], { type: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document' }), 'user-corrected.docx', input)
    const mutation = await this.data(`${collection(kind)}/${encodeURIComponent(id)}`, { method: 'PUT', json: { title: input.title, company: input.company ?? '', location: '', text: content, expected_revision: input.expectedRevision, idempotency_key: input.requestKey } })
    return this.indexMutation(mutation, input.requestKey)
  }

  private async indexMutation(mutation: NativeObject, requestKey: string): Promise<RagDocument> {
    const document = normalizeDocument(object(mutation.document), []), version = object(mutation.version)
    if (document.versionId !== version.id) throw new RagError('这次操作已保存为历史版本，当前资料又有更新，请刷新后核对。', 409, 'version_changed')
    if (version.source_kind === 'manual') {
      assertUsableText(text(version.extracted_text))
      return this.publish(document, undefined, jobOperationKey(requestKey, 'version-index'))
    }
    return this.indexFile(document, requestKey)
  }

  async reprocess(id: string, kind: RagDocumentKind, versionId: string, expectedRevision: number, requestKey: string, extractionRunId?: string): Promise<RagDocument> {
    const detail = await this.detail(id, kind), version = this.version(detail, id, kind, versionId), document = normalizeDocument(object(detail.document), [])
    if (document.versionId !== versionId || document.revision !== expectedRevision) throw new RagError('资料版本已变化，请刷新后再处理。', 409, 'version_changed')
    if (version.source_kind === 'manual') { assertUsableText(text(version.extracted_text)); return this.publish(document, undefined, jobOperationKey(requestKey, 'reprocess-index')) }
    let runId = extractionRunId
    if (runId) {
      const run = await this.data(`/career/extractions/${encodeURIComponent(runId)}`)
      if (run.document_id !== id || run.version_id !== versionId || run.document_kind !== kind) throw new RagError('解析记录不属于这个版本。', 404, 'extraction_not_found')
      const retried = await this.data(`/career/extractions/${encodeURIComponent(runId)}/retry`, { json: { idempotency_key: jobOperationKey(requestKey, 'extraction-retry') } })
      runId = text(retried.id)
    } else {
      const runs = await this.extractionRuns(id, versionId, kind), latest = runs[0]
      if (latest?.status === 'succeeded') {
        try { await this.outputText(text(latest.id)); runId = text(latest.id) }
        catch (error) {
          if (!(error instanceof RagError) || !['source_text_empty', 'source_text_unreadable'].includes(error.code)) throw error
          runId = await this.parse(document, jobOperationKey(requestKey, 'extraction-start'))
        }
      }
      else if (latest && activeExtractions.has(text(latest.status))) runId = text(latest.id)
      else if (latest && failedExtractions.has(text(latest.status))) throw new RagError('这次失败需要明确选择重试，或上传/校正成新版本。', 409, 'extraction_retry_required')
      else runId = await this.parse(document, jobOperationKey(requestKey, 'extraction-start'))
    }
    await this.waitExtraction(runId)
    return this.publish(document, runId, jobOperationKey(requestKey, 'reprocess-index'))
  }

  private async extractionRuns(id: string, versionId: string, kind: RagDocumentKind): Promise<NativeObject[]> {
    return this.all(`${collection(kind)}/${encodeURIComponent(id)}/versions/${encodeURIComponent(versionId)}/extractions`)
  }

  private async outputText(runId: string): Promise<string> {
    const output = await this.data(`/career/extractions/${encodeURIComponent(runId)}/output`)
    const content = text(output.markdown)
    assertUsableText(content)
    return content
  }

  private async documentState(record: NativeObject, sources: NativeObject[], detail?: NativeObject): Promise<DocumentState> {
    let document = normalizeDocument(record, sources)
    if (detail) {
      const version = rows(detail.versions).find(item => item.id === document.versionId)
      if (version?.source_kind === 'file' && version.file_name) document = { ...document, fileName: text(version.file_name) }
    }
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
    return this.waitExtraction(text(run.id), document)
  }
  private async waitExtraction(runId: string, initial?: RagDocument): Promise<string> {
    for (let attempt = 0; attempt < 100; attempt += 1) {
      const current = await this.data(`/career/extractions/${encodeURIComponent(runId)}`)
      if (current.status === 'succeeded') { await this.outputText(runId); return runId }
      // The worker has cancelled the original parse. Retry only this specific
      // timeout through the authenticated endpoint, never by uploading again.
      if (initial && current.status === 'failed' && current.attempt === 1 && current.id === runId &&
          current.error && object(current.error).code === 'lease_check_timeout' && object(current.error).retryable === true &&
          current.document_id === initial.id && current.document_kind === initial.kind && current.version_id === initial.versionId) {
        const latest = object((await this.detail(initial.id, initial.kind)).document)
        if (latest.current_version_id !== initial.versionId) throw new RagError('原件版本已变化，请刷新后重新选择。', 409, 'version_changed')
        const retry = await this.data(`/career/extractions/${encodeURIComponent(runId)}/retry`, {
          json: { idempotency_key: jobOperationKey(runId, 'lease-timeout-retry') },
        })
        const child = text(retry.id)
        if (!child || child === runId || retry.parent_run_id !== runId || retry.attempt !== 2 ||
            retry.document_id !== initial.id || retry.document_kind !== initial.kind || retry.version_id !== initial.versionId) {
          throw new RagError('无法核对重试记录，请刷新后查看。', 502, 'invalid_rag_response')
        }
        return this.waitExtraction(child)
      }
      if (failedExtractions.has(text(current.status))) throw extractionFailure(current)
      if (!activeExtractions.has(text(current.status))) throw new RagError('资料服务返回了无法核对的解析状态，请稍后重试。', 502, 'invalid_rag_response')
      await new Promise(resolve => setTimeout(resolve, 500))
    }
    throw new RagError('解析仍在进行，请稍后刷新资料。', 504, 'extraction_pending')
  }

  private async publish(document: RagDocument, extractionRunId?: string, idempotencyKey: string = randomUUID()): Promise<RagDocument> {
    const record = object((await this.detail(document.id, document.kind)).document)
    if (record.current_version_id !== document.versionId) throw new RagError('当前资料已有新版本，本次未将旧版作为当前资料处理。', 409, 'version_changed')
    await this.data('/career/knowledge/sources', { json: {
      document_kind: document.kind, document_id: document.id, version_id: document.versionId,
      ...(extractionRunId ? { extraction_run_id: extractionRunId } : {}),
      explicit_confirm: true, idempotency_key: idempotencyKey,
    } })
    const deadline = Date.now() + 10000
    for (let attempt = 0; attempt < 20; attempt++) {
      const current = await this.document(document.id, document.kind)
      if (current.versionId !== document.versionId) throw new RagError('资料版本在处理期间已变化，请刷新后核对。', 409, 'version_changed')
      if (current.status === 'ready') return current
      if (current.status === 'failed' || Date.now() >= deadline) break
      // Publication may enqueue indexing; only read its durable state, never publish it again.
      await new Promise(resolve => setTimeout(resolve, 250))
    }
    throw new RagError('原件已保存，但个人检索索引尚未就绪。', 503, 'index_not_ready')
  }

  async uploadResume(file: Blob, title: string, filename = 'resume.pdf', requestKey: string = randomUUID()): Promise<RagDocument> {
    if (!file.size || file.size > 10 * 1024 * 1024 || !/\.(pdf|docx)$/i.test(filename)) {
      throw new RagError('请上传不超过 10 MB 的 PDF 或 DOCX 简历。', 422, 'invalid_resume_file')
    }
    const form = new FormData()
    form.set('title', title)
    form.set('idempotency_key', requestKey)
    form.set('file', file, filename)
    const mutation = await this.data('/career/resumes', { form })
    return this.indexMutation(mutation, requestKey)
  }

  private async indexFile(document: RagDocument, requestKey?: string): Promise<RagDocument> {
    try {
      if (requestKey) {
        const existing = await this.document(document.id, document.kind)
        if (existing.versionId !== document.versionId) throw new RagError('这次原件操作对应旧版本，当前资料已有更新，请核对历史。', 409, 'version_changed')
        if (existing.status === 'ready') return existing
      }
      const runId = await this.parse(document, requestKey ? jobOperationKey(requestKey, 'job-file-parse') : undefined)
      return await this.publish(document, runId, requestKey ? jobOperationKey(requestKey) : undefined)
    } catch (cause) {
      if (!(cause instanceof RagError)) throw cause
      if (cause.code === 'version_changed') throw cause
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
    return { ...await this.indexMutation(mutation, requestKey), fileName: filename }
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
    if (mutation.version && object(mutation.version).id !== object(mutation.document).current_version_id) throw new RagError('原操作已保留为历史版本，请刷新当前资料。', 409, 'version_changed')
    const document = normalizeDocument(object(mutation.document), [])
    try {
      if (idempotencyKey) {
        const existing = await this.document(document.id, 'job')
        if (existing.versionId !== document.versionId) throw new RagError('原操作对应的岗位版本已变更，请核对历史。', 409, 'version_changed')
        if (existing.status === 'ready') return existing
      }
      return await this.publish(document, undefined, idempotencyKey ? jobOperationKey(idempotencyKey) : undefined)
    }
    catch (cause) {
      if (!(cause instanceof RagError)) throw cause
      if (cause.code === 'version_changed') throw cause
      return { ...document, status: 'failed', error: cause.message }
    }
  }

  async deleteDocument(id: string, kind: RagDocumentKind, revision?: number): Promise<void> {
    const detail = await this.detail(id, kind), record = object(detail.document)
    if (revision !== undefined && record.revision !== revision) throw new RagError('资料已更新，请重新确认删除范围。',409,'document_changed')
    this.version(detail, id, kind, text(record.current_version_id))
    for (const source of await this.sources()) {
      if (source.authority !== 'authorized' || !source.source || text(object(source.source).document_id).toLowerCase() !== id.toLowerCase()) continue
      await this.data(`/career/knowledge/sources/${encodeURIComponent(text(source.policy_id))}?expected_generation=${number(source.generation)}`, { method: 'DELETE' })
    }
    await this.request(`${collection(kind)}/${encodeURIComponent(id)}?expected_revision=${number(record.revision)}`, { method: 'DELETE' })
  }

  async search(query: string, selections: RagSelection[] = [], snapshot?: NativeObject[], topK = 8, mode: RagSearchMode = 'hybrid'): Promise<RagSearchResult> {
    if (!selections.length) return { mode, query, selections: [], hits: [] }
    if (selections.length > 20 || !query.trim()) throw new RagError('请选择至多 20 份资料并填写检索内容。', 422, 'invalid_search')
    const sources = snapshot ?? await this.sources()
    const byPolicy = new Map(sources.map(source => [text(source.policy_id), source]))
    for (const selection of selections) {
      const source = byPolicy.get(selection.policyId)
      if (!source || source.search_blocked || source.authority !== 'authorized' || source.index_state !== 'published' || source.generation !== selection.generation) {
        throw new RagError('选中的资料已变化或不可检索，请重新选择。', 409, 'stale_search_selection')
      }
      const basis = source.source ? object(source.source) : undefined
      const runId = basis ? text(basis.extraction_run_id) : ''
      if (runId) await this.outputText(runId)
    }
    const path = '/career/knowledge/search'
    const response = await this.send(path, { searchMode: mode, json: {
      query, top_k: topK, selections: selections.map(s => ({ policy_id: s.policyId, generation: s.generation })),
    } })
    const payload = await this.parseResponse(path, response)
    // Older Career servers ignore the mode header and always perform keyword search.
    const actual = response.headers.get('X-Career-Search-Mode') ?? 'keyword'
    if (actual !== mode && actual !== 'keyword') throw new RagError('检索模式与请求不一致，请稍后重试。', 502, 'invalid_search_mode')
    const hits = rows(payload.data).map(hit => normalizeHit(hit, byPolicy))
    for (const hit of hits) {
      const basis = object(byPolicy.get(hit.source.policyId)?.source)
      if (!selections.some(s => s.policyId === hit.source.policyId && s.generation === hit.source.generation) ||
          basis.document_id !== hit.documentId || basis.version_id !== hit.source.versionId) {
        throw new RagError('引用与所选资料版本不一致，请刷新。',409,'stale_search_selection')
      }
    }
    return { mode: actual, query, selections, hits }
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

function extractionView(run: NativeObject): DocumentExtraction {
  const status = text(run.status)
  if (!['queued', 'running', 'succeeded', 'failed', 'cancelled', 'timed_out'].includes(status)) throw new RagError('解析记录状态无法核对。', 502, 'invalid_rag_response')
  return { id: text(run.id), status: status as DocumentExtraction['status'], attempt: number(run.attempt), createdAt: text(run.created_at),
    retryable: !!run.error && object(run.error).retryable === true, error: failedExtractions.has(status) ? extractionFailure(run).message : null }
}
