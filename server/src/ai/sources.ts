import { createHash } from 'node:crypto'
import { AppError, notFound } from '../errors.js'
import type { RagClient } from '../rag/client.js'
import type { RagDocument, RagHit } from '../rag/types.js'
import type { PreparedSource, SourcePin } from './types.js'

export async function documentCatalog(rag: RagClient): Promise<RagDocument[]> {
  const [resumes, jobs] = await Promise.all([rag.listDocuments('resume'), rag.listDocuments('job')])
  return [...resumes, ...jobs]
}

export async function prepareSources(rag: RagClient, ids: string[]): Promise<PreparedSource[]> {
  if (!ids.length) return []
  const catalog = await documentCatalog(rag)
  const sources: PreparedSource[] = []
  let length = 0
  for (const id of [...ids].sort()) {
    const document = catalog.find(item => item.id === id)
    if (!document) throw notFound()
    if (document.status !== 'ready' || !document.policyId || !document.generation) {
      throw new AppError(409, 'source_not_ready', '选中的资料尚未完成解析和个人索引，请先刷新资料。')
    }
    const extracted = await rag.readText(id, document.kind)
    if (extracted.versionId !== document.versionId) throw sourceChanged()
    length += Array.from(extracted.text).length
    if (length > 80_000) throw new AppError(422, 'source_too_large', '本次资料较多，请减少选择后分次处理。')
    sources.push({ text: extracted.text, pin: {
      id, kind: document.kind, title: document.title, versionId: document.versionId,
      policyId: document.policyId, generation: document.generation,
      textSha256: createHash('sha256').update(extracted.text).digest('hex'),
    } })
  }
  return sources
}

export async function guardSources(rag: RagClient, pins: SourcePin[]): Promise<void> {
  if (!pins.length) return
  const documents = await documentCatalog(rag)
  for (const pin of pins) {
    const current = documents.find(document => document.id === pin.id && document.kind === pin.kind)
    if (!current || current.status !== 'ready' || current.versionId !== pin.versionId || current.policyId !== pin.policyId || current.generation !== pin.generation) throw sourceChanged()
  }
}

export async function searchSources(rag: RagClient, pins: SourcePin[], query: string): Promise<RagHit[]> {
  await guardSources(rag, pins)
  const result = await rag.search(query, pins.map(pin => ({ policyId: pin.policyId, generation: pin.generation })))
  const allowed = new Map(pins.map(pin => [pin.policyId, pin]))
  const valid = result.hits.every(hit => {
    const pin = allowed.get(hit.source.policyId)
    return pin && hit.documentId === pin.id && hit.source.generation === pin.generation && hit.source.versionId === pin.versionId
  })
  if (!valid) throw new AppError(502, 'invalid_citation_source', '检索引用与选定资料不一致，本次任务已停止。')
  return result.hits
}

export function sourceChanged(): AppError {
  return new AppError(409, 'source_changed', '资料已更新、删除或撤权，本次任务已停止。请重新选择当前资料。')
}
