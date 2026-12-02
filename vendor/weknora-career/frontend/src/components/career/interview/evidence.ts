import type { InterviewMessage } from '../../../types/careerInterview'
export interface InterviewSource { id: string; kind: 'resume' | 'job'; text: string }
export interface SourceReference { source_id: string; start: number; end: number; quote: string }
export interface AnswerReference { answer_id: string; start: number; end: number; quote: string }
export const rubricDimensions = ['relevance', 'reasoning', 'evidence_specificity', 'communication'] as const
export type RubricDimension = typeof rubricDimensions[number]
export const rubricLabels: Record<RubricDimension, string> = { relevance: '切题程度', reasoning: '推理与权衡', evidence_specificity: '举例与证据具体性', communication: '表达与结构' }
export interface InterviewDimension { id: RubricDimension; status: 'assessed' | 'insufficient_evidence'; score: number | null; assessment: string; evidence: AnswerReference[]; improvement: string }
export interface InterviewReview { rubric_version: string; assessment_kind: 'model_subjective'; dimensions: InterviewDimension[] }
export type EvidenceResult = { status: 'verified'; before: string; quote: string; after: string } | { status: 'unavailable' | 'invalid'; reason: string }
function exactEvidence(text: string | undefined, reference: { start: number; end: number; quote: string }): EvidenceResult {
 if (!Number.isInteger(reference.start) || !Number.isInteger(reference.end) || reference.start < 0 || reference.end <= reference.start || typeof reference.quote !== 'string' || !reference.quote.trim() || Array.from(reference.quote).length > 1000) return { status: 'invalid', reason: '引用范围或文本无效' }
 if (text === undefined) return { status: 'unavailable', reason: '尚未取得当前有权读取的固定原文，不能核对引用' }
 const points = Array.from(text)
 if (reference.end > points.length || points.slice(reference.start, reference.end).join('') !== reference.quote) return { status: 'invalid', reason: '引用与该固定原文不逐字相等' }
 return { status: 'verified', before: points.slice(Math.max(0, reference.start - 80), reference.start).join(''), quote: reference.quote, after: points.slice(reference.end, reference.end + 80).join('') }
}
export function verifySourceReference(reference: SourceReference, sources: readonly InterviewSource[]): EvidenceResult {
 const matches = sources.filter(source => source.id === reference.source_id)
 if (matches.length > 1) return { status: 'invalid', reason: '来源标识不唯一' }
 return exactEvidence(matches[0]?.text, reference)
}
export function verifyAnswerReference(reference: AnswerReference, transcript: readonly InterviewMessage[]): EvidenceResult {
 const matches = transcript.filter(message => message.id === reference.answer_id)
 if (!matches.length) return { status: 'unavailable', reason: '当前可访问的会话中没有对应回答，不能核对引用' }
 const answer = matches[0]!
 if (matches.length !== 1 || answer.role !== 'user' || answer.kind !== 'answer' || !answer.text.trim()) return { status: 'invalid', reason: '引用必须来自实际非空回答，不能来自问题或跳过记录' }
 return exactEvidence(answer.text, reference)
}
function record(value: unknown): value is Record<string, unknown> { return !!value && typeof value === 'object' && !Array.isArray(value) }
/** Runtime structure check is not a factual or semantic evaluation of model feedback. */
export function validInterviewReview(value: unknown): value is InterviewReview {
 if (!record(value) || value.assessment_kind !== 'model_subjective' || value.rubric_version !== 'interview-subjective-evidence-v1' || !Array.isArray(value.dimensions) || value.dimensions.length !== 4) return false
 const seen = new Set<string>()
 for (const dimension of value.dimensions) {
  if (!record(dimension) || typeof dimension.id !== 'string' || !rubricDimensions.includes(dimension.id as RubricDimension) || seen.has(dimension.id) || typeof dimension.assessment !== 'string' || !dimension.assessment.trim() || typeof dimension.improvement !== 'string' || !dimension.improvement.trim() || !Array.isArray(dimension.evidence) || dimension.evidence.length > 8) return false
  seen.add(dimension.id)
  if (dimension.status === 'insufficient_evidence') { if (dimension.score !== null || dimension.evidence.length !== 0) return false }
  else if (dimension.status === 'assessed') {
   if (!Number.isInteger(dimension.score) || Number(dimension.score) < 0 || Number(dimension.score) > 4 || dimension.evidence.length === 0) return false
   if (dimension.evidence.some(ref => !record(ref) || typeof ref.answer_id !== 'string' || !ref.answer_id || typeof ref.quote !== 'string' || !ref.quote.trim() || !Number.isInteger(ref.start) || !Number.isInteger(ref.end) || Number(ref.start) < 0 || Number(ref.end) <= Number(ref.start))) return false
  } else return false
 }
 return true
}
