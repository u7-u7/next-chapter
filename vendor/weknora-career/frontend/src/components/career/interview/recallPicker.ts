import type { InterviewMemorySelection, InterviewRecallSelection } from '../../../types/careerMemoryContext'
import {memoryUsageAllowed,validMemoryUsagePolicy} from '../../../views/career/memory'
import type {MemoryUsagePolicy} from '../../../types/careerMemory'
import type { MemoryRecallMemory } from '../../../types/careerMemoryRecall'
export interface InterviewRecallChoice { queryId: string; expiresAt: string; memory: MemoryRecallMemory }
export interface InterviewRecallPin { selection: InterviewMemorySelection & { recall: InterviewRecallSelection }; queryExpiresAt: string; useUntil: string; usagePolicy:MemoryUsagePolicy }
export function mergeInterviewMemories(manual: readonly InterviewMemorySelection[], recalled: readonly InterviewMemorySelection[]): InterviewMemorySelection[] | null {
 const values=[...manual,...recalled]
 if(values.length>5||new Set(values.map(v=>v.memory_id)).size!==values.length||manual.some(v=>v.recall!==undefined)||recalled.some(v=>!v.recall))return null
 return values.map(v=>({...v,...(v.recall?{recall:{...v.recall}}:{})}))
}
export function recallPin(choice: InterviewRecallChoice, excluded: readonly string[], current: readonly InterviewRecallPin[], maxSelections=5, now=Date.now()): InterviewRecallPin | null {
 const m=choice.memory, id=(value:string)=>/^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(value)
 if(!memoryUsageAllowed({status:'confirmed',usage_policy:m.usage_policy},'interview_practice',now)||!validMemoryUsagePolicy(m.usage_policy)||Date.parse(m.usage_policy.use_until)<Date.parse(m.use_until)||current.length>=maxSelections||current.length>=5||excluded.includes(m.memory_id)||current.some(v=>v.selection.memory_id===m.memory_id)||!id(choice.queryId)||!id(m.projection_id)||!id(m.memory_id)||!Number.isSafeInteger(m.memory_revision)||m.memory_revision<2||m.memory_revision>100||!Number.isFinite(Date.parse(choice.expiresAt))||Date.parse(choice.expiresAt)<=now||!Number.isFinite(Date.parse(m.use_until))||Date.parse(m.use_until)<=now)return null
 return {selection:{memory_id:m.memory_id,expected_revision:m.memory_revision,recall:{query_id:choice.queryId,projection_id:m.projection_id}},queryExpiresAt:choice.expiresAt,useUntil:m.use_until,usagePolicy:{purposes:[...m.usage_policy.purposes],use_until:m.usage_policy.use_until}}
}
export function freshRecallPins(values: readonly InterviewRecallPin[], now=Date.now()) {return values.every(v=>Date.parse(v.queryExpiresAt)>now&&Date.parse(v.useUntil)>now&&Date.parse(v.usagePolicy.use_until)>now)}
