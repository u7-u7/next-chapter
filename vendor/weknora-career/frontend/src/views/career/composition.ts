import type { CareerComposition, CareerCompositionBlock } from '../../types/career'
import { validPartition, type CompositionGroup, type ConfirmedBlock } from '../../components/career/compositionBlocks'
import type { MatchSource } from './matchSource'
import { matchPinMatches } from './matching'
export const toEditorBlocks = (items: CareerCompositionBlock[]): ConfirmedBlock[] => items.map(b => ({ ID: b.id, GroupIDs: [...b.group_ids], Confirmed: b.confirmed, Movable: b.movable }))
export const toWireBlocks = (items: ConfirmedBlock[]): CareerCompositionBlock[] => items.map(b => ({ id: b.ID, group_ids: [...b.GroupIDs], confirmed: b.Confirmed, movable: b.Movable }))
export function originalGroups(source: MatchSource): CompositionGroup[] {
  const result: CompositionGroup[] = []
  for (const c of source.structure.claims) {
    const last = result.at(-1)
    if (last?.id === c.group_id) (last.claims as typeof source.structure.claims).push(c)
    else result.push({ id: c.group_id, claims: [c] })
  }
  return result
}
function equal(a: unknown, b: unknown): boolean {
  if (a === b) return true
  if (!a || !b || typeof a !== 'object' || typeof b !== 'object') return false
  if (Array.isArray(a) !== Array.isArray(b)) return false
  const keys = Object.keys(a), other = Object.keys(b)
  return keys.length === other.length && keys.every(k => Object.hasOwn(b, k) && equal((a as Record<string, unknown>)[k], (b as Record<string, unknown>)[k]))
}
export function validateComposition(value: CareerComposition, r: MatchSource, j: MatchSource): boolean {
  try {
    if (!value?.id || !Number.isInteger(value.revision) || value.revision < 1 || value.revision > 50 || !matchPinMatches(value.basis.resume, r) || !matchPinMatches(value.basis.job, j) || value.generation_available !== false || value.export_available !== false) return false
    const state = value.review_state
    if (!state || !Number.isInteger(state.resume_current_revision) || !Number.isInteger(state.job_current_revision) || state.resume_current_revision < r.structure.revision || state.job_current_revision < j.structure.revision || state.resume_changed !== (state.resume_current_revision !== r.structure.revision) || state.job_changed !== (state.job_current_revision !== j.structure.revision)) return false
    const groups = originalGroups(r), ids = groups.map(g => g.id)
    if (!equal(value.before_order, ids) || !equal(value.after_order, ids) || value.groups.length !== groups.length) return false
    if (!value.groups.every((g, i) => g.id === groups[i]!.id && g.kind === groups[i]!.claims[0]?.kind && g.eligible === false && equal(g.members, groups[i]!.claims))) return false
    const review = value.boundary_review
    if (value.stage === 'baseline') return !review && value.revision === 1
    if (value.stage !== 'boundary_reviewed' || !review || value.revision < 2) return false
    if (review.resume_id !== r.structure.id || review.resume_revision !== r.structure.revision || !equal(review.resume_basis, r.structure.basis) || review.job_id !== j.structure.id || review.job_revision !== j.structure.revision || !equal(review.job_basis, j.structure.basis)) return false
    return validPartition(groups, toEditorBlocks(review.blocks))
  } catch { return false }
}
export function compositionError(error: unknown, write = false): string {
 const e = error as { status?: number; $httpStatus?: number; error?: { code?: number } } | null, status = e?.status ?? e?.$httpStatus
 if (status === 409 || e?.error?.code === 1005) return '编排修订发生冲突。边界草稿已保留，请核对最新修订；不会自动覆盖或合并。'
 if (status === 413) return '达到编排草稿、修订或容量限制；不会删除历史腾空间。请检查大小或减少新的草稿。'
 if (status === 404 || e?.error?.code === 1003) return '编排草稿或固定来源已不存在 / 不可访问；删除后不会自动重建。'
 if (status === 401 || status === 403 || [1001,1002].includes(e?.error?.code || 0)) return '当前登录或成员权限不能访问这份私有材料，请核对账号与工作空间。'
 if (status === 400 || status === 422 || e?.error?.code === 1010) return '边界或固定来源不符合要求。请保持完整有序分组；允许移动前须明确确认边界且全部条目已确认。'
 return write ? '写入结果尚未确认；草稿和创建意图已保留，请先核对服务端结果，再决定是否重试。' : '无法读取真实编排草稿或校验固定来源，请重试；不会填入模拟内容。'
}
