import type { CareerClaim, CareerClaimField, CareerClaimInput, CareerClaimKind, CareerClaimStatus, CareerDocumentKind, CareerStructure, CareerStructureBasis, CareerStructureSummary } from '../../types/career'

export const claimKinds: Record<CareerClaimKind, string> = { education: '教育', experience: '经历', project: '项目', skill: '技能', jd_requirement: '岗位要求', unclassified: '未分类' }
export const kindsForSource = (kind: CareerDocumentKind) => (Object.keys(claimKinds) as CareerClaimKind[]).filter(value => kind === 'job' ? value === 'jd_requirement' || value === 'unclassified' : value !== 'jd_requirement')
export const claimFields: Record<CareerClaimField, string> = { statement: '原文陈述', institution: '院校', degree: '学位', major: '专业', organization: '组织', role: '角色', name: '名称', description: '描述', skill_name: '技能名称', requirement: '要求' }
export const fieldsByKind: Record<CareerClaimKind, CareerClaimField[]> = { education: ['statement','institution','degree','major','description'], experience: ['statement','organization','role','description'], project: ['statement','name','organization','role','description'], skill: ['statement','skill_name','description'], jd_requirement: ['statement','requirement','description'], unclassified: ['statement','description'] }
export const claimStatuses: Record<CareerClaimStatus, string> = { proposed: '待审阅', confirmed: '已确认', rejected: '已拒绝' }
export function claimDraft(claim: CareerClaimInput): CareerClaimInput { return { id: claim.id, group_id: claim.group_id, kind: claim.kind, field: claim.field, value: claim.value, status: claim.status, evidence: claim.evidence.map(e => ({ start: e.start, end: e.end })) } }
export const newGroupId = () => crypto.randomUUID()
export function newClaim(): CareerClaimInput { return { id: crypto.randomUUID(), group_id: crypto.randomUUID(), kind: 'unclassified', field: 'statement', value: '', status: 'proposed', evidence: [] } }
export const canonicalClaims = (claims: CareerClaimInput[]) => JSON.stringify(claims.map(claimDraft))
export function updateClaim(claim: CareerClaimInput, patch: Partial<CareerClaimInput>): CareerClaimInput {
  const next = { ...claimDraft(claim), ...patch }
  const changed = canonicalClaims([{ ...next, status: claim.status }]) !== canonicalClaims([claim])
  return changed ? { ...next, status: 'proposed' } : next
}
export function claimProvenance(claim: CareerClaimInput, runes: string[]) {
  const evidence = claim.evidence
  const literal = evidence.length === 1 && validRange(evidence[0]!, runes.length) && runes.slice(evidence[0]!.start, evidence[0]!.end).join('') === claim.value
  return { origin: literal ? 'source_literal' : 'manual', use: literal ? 'support' : evidence.length ? 'context' : 'none' }
}
export function validRange(range: { start: number; end: number }, length: number) { return Number.isInteger(range.start) && Number.isInteger(range.end) && range.start >= 0 && range.end > range.start && range.end <= length && range.end - range.start <= 4000 }
export async function textDigest(text: string) {
  const bytes = new TextEncoder().encode(text)
  const digest = await crypto.subtle.digest('SHA-256', bytes)
  return Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, '0')).join('')
}
export type StructureSource = { documentId: string; versionId: string; kind: CareerDocumentKind; sourceSha256: string; extractionRunId: string | null; textSha256: string; sourceText: string }
export function structureBasisMatches(basis: CareerStructureBasis, source: StructureSource) {
  return !!basis && (source.kind !== 'resume' || !!source.extractionRunId) && basis.document_id === source.documentId && basis.version_id === source.versionId && basis.document_kind === source.kind && basis.source_sha256 === source.sourceSha256 && basis.text_sha256 === source.textSha256 && basis.extraction_run_id === source.extractionRunId && basis.source_provenance === (source.kind === 'resume' ? 'extracted_resume' : source.extractionRunId ? 'extracted_job' : 'provided_job_text') && (source.extractionRunId ? typeof basis.parser_version === 'string' && !!basis.parser_version : basis.parser_version === null) && basis.schema_version === 'career-structure-v1' && typeof basis.ruleset_version === 'string' && !!basis.ruleset_version
}
export const structureEditable = (basis: CareerStructureBasis) => basis.schema_version === 'career-structure-v1' && basis.ruleset_version === 'literal-sections-v1'
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/
export function validateClaims(claims: CareerClaimInput[], text: string, sourceKind?: CareerDocumentKind): string | null {
  if (!Array.isArray(claims)) return '条目列表无效。'
  if (claims.length > 200) return '每份候选集最多 200 个条目。'
  const groups = new Map<string, string>()
  const seen = new Set<string>(), length = Array.from(text).length
  for (const claim of claims) {
    if (!claim || !Array.isArray(claim.evidence) || typeof claim.value !== 'string') return '条目或证据列表无效。'
    if (!uuid.test(claim.id) || !uuid.test(claim.group_id) || seen.has(claim.id)) return '条目标识无效或重复，请重新打开已保存的候选集。'
    seen.add(claim.id)
    if (groups.has(claim.group_id) && groups.get(claim.group_id) !== claim.kind) return '同一分组内的条目必须使用相同分类。'
    groups.set(claim.group_id, claim.kind)
    if (!Object.hasOwn(claimKinds, claim.kind) || !Object.hasOwn(claimFields, claim.field) || !Object.hasOwn(claimStatuses, claim.status)) return '条目分类、字段或状态无效。'
    if (sourceKind && !kindsForSource(sourceKind).includes(claim.kind)) return '该分类不适用于当前简历或岗位来源。'
    if (!fieldsByKind[claim.kind].includes(claim.field)) return '该字段不适用于当前分类。'
    if (!claim.value.trim().length || Array.from(claim.value).length > 4000 || /[\x00-\x08\x0B\x0C\x0E-\x1F\x7F-\x9F]/.test(claim.value) || /[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/.test(claim.value)) return '每个值需为 1–4000 个有效 Unicode 字符；保留原始空白，不自动改写。'
    if (claim.evidence.length > 5 || claim.evidence.some(range => !range || !validRange(range, length)) || new Set(claim.evidence.map(range => `${range?.start}:${range?.end}`)).size !== claim.evidence.length) return '每项最多 5 段证据；范围需为有效的 Unicode 字符区间 [start,end)，每段最多 4000 字符。'
  }
  if (new TextEncoder().encode(JSON.stringify({ expected_revision: 1, claims: claims.map(claimDraft) })).length > 1024 * 1024) return '当前整体草稿超过 1 MiB 请求限制。请减少条目内容，不会静默截断。'
  return null
}
export async function validateStructure(structure: CareerStructure, source: StructureSource) {
  if (!structure || !structureBasisMatches(structure.basis, source) || !Array.isArray(structure.claims) || validateClaims(structure.claims, source.sourceText, source.kind) || !Number.isInteger(structure.revision) || structure.revision < 1) return false
  const runes = Array.from(source.sourceText), hashes = new Map<string, Promise<string>>()
  for (const claim of structure.claims) {
    const provenance = claimProvenance(claim, runes)
    if (claim.origin !== provenance.origin || claim.evidence_use !== provenance.use) return false
    for (const evidence of claim.evidence) {
      const quote = runes.slice(evidence.start, evidence.end).join('')
      if (evidence.quote !== quote || !['full', 'partial', 'unknown'].includes(evidence.coverage) || !Array.isArray(evidence.locators)) return false
      if (!hashes.has(quote)) hashes.set(quote, textDigest(quote))
      if (evidence.quote_sha256 !== await hashes.get(quote)) return false
      if (evidence.locators.some(locator => locator.source_hash && locator.source_hash !== source.sourceSha256)) return false
    }
  }
  return true
}
export function summaryMatches(summary: CareerStructureSummary, source: StructureSource) { return structureBasisMatches(summary.basis, source) }
export function structureError(error: unknown, writing = false) {
  const value = error as { status?: number; $httpStatus?: number; error?: { code?: number; details?: { reason?: string } } } | null
  const status = value?.status ?? value?.$httpStatus
  if (status === 409 || value?.error?.code === 1005) return '已保存修订或生成请求发生冲突。草稿仍保留，请核对服务端最新内容；不会覆盖另一页面的审阅。'
  if (status === 413 || value?.error?.details?.reason === 'structure_capacity_exceeded') return '已达到条目、证据、修订或存储限制。请核对 200 条目 / 每项 5 段证据 / 每集 50 修订 / 每原件 20 集 / 每集 1 MiB 等边界，不会自动删除已确认历史。'
  if (status === 404 || value?.error?.code === 1003) return '候选集或原件不存在，或已不可访问；请重新核对来源。'
  if (status === 403 || value?.error?.code === 1002) return '当前账号或工作空间无权访问此私人审阅记录。'
  if (status === 401 || value?.error?.code === 1001) return '登录状态已失效，请重新登录。'
  if (status === 400 || status === 422 || value?.error?.code === 1010) return '条目或来源范围不符合约定，请检查草稿后重试。'
  return writing ? '写入结果尚未确认，草稿与请求意图已保留。请先核对保存结果或刷新候选集；不要假定失败意味着服务端没有保存。' : '暂时无法读取结构化审阅，请重试；不会用示例内容替代。'
}
export function structureDiagnostic(code: string) {
  const messages: Record<string, string> = { missing_recognized_section: '未发现规则可识别的分类；这不代表来源没有相关经历。', proposed_claims: '仍有条目待人工审阅。', unclassified_claims: '仍有未分类的条目。', manual_claims: '手工陈述需要自行核实；上下文引用不是资历真实性证明。' }
  return messages[code] || '规则提示：请结合来源逐项人工复核；此提示不是诊断分数。'
}
