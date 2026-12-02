import type { CareerGoal, CareerGoalCreate, CareerProfile, CareerProfileWrite } from '../../types/career'
import { mergeRevisionValue } from './state'
export const emptyProfile = (): CareerProfileWrite => ({ expected_revision: 0, display_name: '', education_level: '', graduation_year: null, city: '', experience_summary: '', skills: [], preferred_locations: [] })
export function profileDraft(profile: CareerProfile | null): CareerProfileWrite {
  if (!profile) return emptyProfile()
  return { expected_revision: profile.revision, display_name: profile.display_name, education_level: profile.education_level, graduation_year: profile.graduation_year, city: profile.city, experience_summary: profile.experience_summary, skills: [...(profile.skills || [])], preferred_locations: [...(profile.preferred_locations || [])] }
}
const profileFieldLabels = {
  display_name: '姓名 / 称呼',
  education_level: '教育背景',
  graduation_year: '毕业年份',
  city: '所在城市',
  experience_summary: '经历概要',
  skills: '已有技能',
  preferred_locations: '意向工作地点',
}
type ProfileField = keyof typeof profileFieldLabels
export type ProfileRevisionChoices = Partial<Record<ProfileField, 'local' | 'latest'>>

export function mergeProfileRevision(base: CareerProfileWrite, draft: CareerProfileWrite, latest: CareerProfileWrite, choices: ProfileRevisionChoices) {
  const value = { ...latest }
  const conflicts: { field: ProfileField; label: string; local: string; latest: string }[] = []
  function mergeField<K extends ProfileField>(field: K) {
    const merged = mergeRevisionValue(base[field], draft[field], latest[field])
    if (!merged) {
      const display = (item: CareerProfileWrite[ProfileField]) => (Array.isArray(item) ? item.join('，') : String(item ?? '')) || '未填写'
      conflicts.push({ field, label: profileFieldLabels[field], local: display(draft[field]), latest: display(latest[field]) })
    }
    value[field] = merged ? merged.value : choices[field] === 'local' ? draft[field] : latest[field]
  }
  for (const field of Object.keys(profileFieldLabels) as ProfileField[]) mergeField(field)
  return { value, conflicts }
}
export const emptyGoal = (): CareerGoalCreate => ({ title: '', target_role: '', target_date: null, priority: 'medium', status: 'active', notes: '' })
export function goalDraft(goal: CareerGoal): CareerGoalCreate {
  return { title: goal.title, target_role: goal.target_role, target_date: goal.target_date, priority: goal.priority, status: goal.status, notes: goal.notes }
}
export const splitTags = (value: string) => value.split(/[,，\n]/u).map(item => item.trim()).filter(Boolean)
const length = (value: string) => [...value.trim()].length
export function validateProfile(value: CareerProfileWrite): string | null {
  if (length(value.display_name) > 80) return '姓名最多 80 个字符。'
  if (length(value.education_level) > 40) return '教育背景最多 40 个字符。'
  if (length(value.city) > 80) return '所在城市最多 80 个字符。'
  if (length(value.experience_summary) > 4000) return '经历概要最多 4000 个字符。'
  if (value.graduation_year !== null && (!Number.isInteger(value.graduation_year) || value.graduation_year < 1950 || value.graduation_year > 2100)) return '毕业年份需为 1950–2100 的整数，或留空。'
  if (value.skills.length > 50 || value.skills.some(item => length(item) > 80)) return '技能最多 50 项，每项最多 80 个字符。'
  if (value.preferred_locations.length > 20 || value.preferred_locations.some(item => length(item) > 80)) return '意向地点最多 20 项，每项最多 80 个字符。'
  return null
}
export function validateGoal(value: CareerGoalCreate): string | null {
  if (!value.title.trim() || length(value.title) > 120) return '目标名称为必填项，最多 120 个字符。'
  if (!value.target_role.trim() || length(value.target_role) > 120) return '目标岗位为必填项，最多 120 个字符。'
  if (length(value.notes) > 4000) return '目标备注最多 4000 个字符。'
  if (!['high', 'medium', 'low'].includes(value.priority) || !['active', 'paused', 'completed'].includes(value.status)) return '请选择有效的优先级与状态。'
  if (value.target_date) {
    const date = new Date(`${value.target_date}T00:00:00Z`)
    if (!/^\d{4}-\d{2}-\d{2}$/.test(value.target_date) || Number(value.target_date.slice(0, 4)) < 1 || Number.isNaN(date.getTime()) || date.toISOString().slice(0, 10) !== value.target_date) return '请选择有效的目标日期。'
  }
  return null
}
