import type { CareerClaim } from '../../types/career'
// Mirrors careercompose.movableField; unknown fields fail closed.
const fieldsByKind: Record<string, readonly string[]> = {
  education: ['statement', 'institution', 'degree', 'major', 'description'],
  experience: ['statement', 'organization', 'role', 'description'],
  project: ['statement', 'name', 'organization', 'role', 'description'],
  skill: ['statement', 'skill_name', 'description'],
  unclassified: ['statement', 'description'],
}
export interface CompositionGroup { id: string; claims: readonly CareerClaim[] }
export interface ConfirmedBlock { ID: string; GroupIDs: string[]; Confirmed: boolean; Movable: boolean }
export function validGroups(groups: readonly CompositionGroup[]): boolean {
  const ids = new Set<string>(); const claims = new Set<string>()
  return groups.length > 0 && groups.every(g => {
    if (!g.id || ids.has(g.id) || !g.claims.length) return false
    ids.add(g.id)
    return g.claims.every(c => {
      if (!c.id || claims.has(c.id) || c.group_id !== g.id) return false
      claims.add(c.id); return true
    })
  })
}
export function initialBlocks(groups: readonly CompositionGroup[], id: () => string): ConfirmedBlock[] {
  return validGroups(groups) ? groups.map(g => ({ ID: id(), GroupIDs: [g.id], Confirmed: false, Movable: false })) : []
}
export function validPartition(groups: readonly CompositionGroup[], blocks: readonly ConfirmedBlock[]): boolean {
  const ids = new Set<string>()
  return validGroups(groups) && blocks.length > 0 && blocks.every(b => {
    if (!b.ID || ids.has(b.ID) || !b.GroupIDs.length || typeof b.Confirmed !== 'boolean' || typeof b.Movable !== 'boolean' || (b.Movable && (!b.Confirmed || !blockEligible(groups, b)))) return false
    ids.add(b.ID); return true
  }) && JSON.stringify(blocks.flatMap(b => b.GroupIDs)) === JSON.stringify(groups.map(g => g.id))
}
export function blockEligible(groups: readonly CompositionGroup[], block: ConfirmedBlock): boolean {
  return block.GroupIDs.length > 0 && block.GroupIDs.every(id => {
    const group = groups.find(g => g.id === id)
    return !!group?.claims.length && group.claims.every(c => c.status === 'confirmed' && c.kind !== 'jd_requirement' && Object.hasOwn(fieldsByKind, c.kind) && fieldsByKind[c.kind]!.includes(c.field))
  })
}
export function mergeBlocks(blocks: readonly ConfirmedBlock[], index: number, id: () => string): ConfirmedBlock[] {
  if (index < 0 || index + 1 >= blocks.length) return blocks.map(b => ({ ...b, GroupIDs: [...b.GroupIDs] }))
  return [...blocks.slice(0, index), { ID: id(), GroupIDs: [...blocks[index]!.GroupIDs, ...blocks[index + 1]!.GroupIDs], Confirmed: false, Movable: false }, ...blocks.slice(index + 2)]
}
export function splitBlock(blocks: readonly ConfirmedBlock[], index: number, after: number, id: () => string): ConfirmedBlock[] {
  const b = blocks[index]
  if (!b || after < 1 || after >= b.GroupIDs.length) return blocks.map(b => ({ ...b, GroupIDs: [...b.GroupIDs] }))
  return [...blocks.slice(0, index), ...[b.GroupIDs.slice(0, after), b.GroupIDs.slice(after)].map(GroupIDs => ({ ID: id(), GroupIDs, Confirmed: false, Movable: false })), ...blocks.slice(index + 1)]
}
export function previewBlocks(groups: readonly CompositionGroup[], blocks: readonly ConfirmedBlock[]) {
  if (!validPartition(groups, blocks)) return []
  return blocks.filter(b => b.Confirmed && b.Movable && blockEligible(groups, b)).map(b => ({ ID: b.ID, groups: b.GroupIDs.map(id => groups.find(g => g.id === id)!) }))
}
