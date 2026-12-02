import type { EvaluationAnswerAttempt } from '@/types/careerEvaluationRun'

export interface GeneratedCitationPreview {
  claim: string
  quote: string
  evidenceId: string
}

interface CitationOutput { candidate_id: string; start: number; end: number; quote: string }
interface ClaimOutput { text: string; citations: CitationOutput[] }

export function generatedReviewPreview(attempt: EvaluationAnswerAttempt) {
  if (attempt.mode !== 'evaluation' || !['succeeded','no_evidence'].includes(attempt.status) ||
      !attempt.output || typeof attempt.output !== 'object') return null
  const output = attempt.output as { status?: unknown; claims?: ClaimOutput[] }
  if (!Array.isArray(output.claims)) return null
  if (output.status === 'insufficient_evidence' && output.claims.length === 0) {
    return { answer:'', citations:[] as GeneratedCitationPreview[], noEvidence:true }
  }
  if (output.status !== 'answered' || attempt.status !== 'succeeded' || !output.claims.length || output.claims.length > 8) return null
  const candidates = new Map((attempt.memory_evidence ?? []).map((e,i): [string, typeof e] => [`c${i+1}`, e]))
  const text: string[] = [], citations: GeneratedCitationPreview[] = []
  for (const claim of output.claims) {
    if (!claim || typeof claim.text !== 'string' || !Array.isArray(claim.citations) || !claim.citations.length || claim.citations.length > 5) return null
    text.push(claim.text)
    for (const ref of claim.citations) {
      const source = candidates.get(ref?.candidate_id)
      if (!source) return null
      const codepoints = Array.from(source.text)
      if (!Number.isInteger(ref.start) || !Number.isInteger(ref.end) || ref.start < 0 ||
          ref.end <= ref.start || ref.end > codepoints.length ||
          codepoints.slice(ref.start, ref.end).join('') !== ref.quote) return null
      citations.push({ claim:claim.text, quote:ref.quote, evidenceId:source.evidence_id })
    }
  }
  return { answer:text.join('\n'), citations, noEvidence:false }
}
