import assert from 'node:assert/strict'
import { test } from 'node:test'
import { readFileSync } from 'node:fs'
import { verifySourceReference, verifyAnswerReference, validInterviewReview, rubricDimensions } from './evidence'
const answer = { id: 'a1', sequence: 2, role: 'user', kind: 'answer', text: '原😀文 <img src="https://invalid.test">' }
const reference = { answer_id: 'a1', start: 1, end: 2, quote: '😀' }
const review = () => ({ rubric_version: 'interview-subjective-evidence-v1', assessment_kind: 'model_subjective', dimensions: rubricDimensions.map(id => ({ id, status: 'assessed', score: 0, assessment: '主观意见', improvement: '建议练习', evidence: [{ ...reference }] })) })
test('exact evidence uses Unicode codepoints and does not normalize original source', () => {
 assert.equal(verifyAnswerReference(reference, [answer]).status, 'verified')
 assert.equal(verifyAnswerReference({ ...reference, end: 3 }, [answer]).status, 'invalid')
 assert.equal(verifySourceReference({ source_id: 'r', start: 0, end: 2, quote: ' a' }, [{ id: 'r', kind: 'resume', text: ' a ' }]).status, 'verified')
 assert.equal(verifySourceReference({ source_id: 'r', start: 0, end: 2, quote: 'a' }, [{ id: 'r', kind: 'resume', text: ' a ' }]).status, 'invalid')
})
test('unavailable sources never become verified quotes; duplicates and invalid ranges fail', () => {
 const ref = { source_id: 'r', start: 0, end: 1, quote: 'a' }
 assert.equal(verifySourceReference(ref, []).status, 'unavailable')
 assert.equal(verifySourceReference({ ...ref, start: -1 }, []).status, 'invalid')
 assert.equal(verifySourceReference(ref, [{ id: 'r', kind: 'resume', text: 'a' }, { id: 'r', kind: 'job', text: 'a' }]).status, 'invalid')
})
test('question or skipped records cannot serve as actual answer evidence', () => {
 assert.equal(verifyAnswerReference(reference, [{ ...answer, role: 'assistant', kind: 'question' }]).status, 'invalid')
 assert.equal(verifyAnswerReference(reference, [{ ...answer, kind: 'skipped', text: '' }]).status, 'invalid')
 assert.equal(verifyAnswerReference(reference, []).status, 'unavailable')
})
test('zero remains assessed and null only means insufficient evidence', () => {
 assert.equal(validInterviewReview(review()), true)
 const missing = review(); Object.assign(missing.dimensions[0]!, { status: 'insufficient_evidence', score: null, evidence: [] }); assert.equal(validInterviewReview(missing), true)
 const invalid = review(); Object.assign(invalid.dimensions[0]!, { status: 'assessed', score: null }); assert.equal(validInterviewReview(invalid), false)
 Object.assign(missing.dimensions[0]!, { score: 0 }); assert.equal(validInterviewReview(missing), false)
})
test('unknown rubric, objective claims, duplicate dimensions and unsupported scores fail', () => {
 for (const field of [{ rubric_version: 'unknown' }, { assessment_kind: 'objective_accuracy' }]) assert.equal(validInterviewReview({ ...review(), ...field }), false)
 const duplicate = review(); duplicate.dimensions[1]!.id = duplicate.dimensions[0]!.id; assert.equal(validInterviewReview(duplicate), false)
 for (const score of [-1, 5, 2.5]) { const bad = review(); bad.dimensions[0]!.score = score; assert.equal(validInterviewReview(bad), false) }
})
test('renderers keep untrusted source and feedback in text interpolation, not HTML', () => {
 const evidence = readFileSync(new URL('./InterviewEvidence.vue', import.meta.url), 'utf8'), feedback = readFileSync(new URL('./InterviewReview.vue', import.meta.url), 'utf8')
 assert.match(evidence, /\{\{ result.quote \}\}/); assert.match(feedback, /\{\{ dimension.assessment \}\}/)
 assert.doesNotMatch(evidence + feedback, /v-html|<Markdown|<img/)
 assert.match(feedback, /不是技术正确率/)
})
