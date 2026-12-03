import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import test from 'node:test'
import { parseRewriteProposal, RewriteReviewReader } from '../src/rewrite-review.js'
import type { TaskRow } from '../src/ai/types.js'
import type { RagDocumentText } from '../src/rag/types.js'
const text = '# 合成候选人\n\n## 教育背景\n合成学校\n\n## 项目经历\n- 合成项目职责\n'
const proposed = text.replace('合成项目职责', '清晰说明的合成项目职责')
const hash = createHash('sha256').update(text).digest('hex')
const pin = { id: 'resume-id', kind: 'resume' as const, title: '合成简历', versionId: 'frozen-v1', policyId: 'policy', generation: 1, textSha256: hash }
function task(): TaskRow { return { id: 'task-id', owner: 'owner-A', request_key: 'synthetic-key', kind: 'rewrite', session_id: null, provider_id: 'synthetic', credential_revision: 1, status: 'succeeded', output: JSON.stringify({ resumeMarkdown: proposed, notes: ['核对事实'] }), citations: [], usage: null, input: { kind: 'rewrite', message: '合成改写请求', documentIds: ['resume-id'], idempotencyKey: 'synthetic-key', modelId: 'synthetic', sourcePins: [pin] }, error: null, created_at: new Date(), updated_at: new Date() } }
function original(): RagDocumentText { return { document: { id: pin.id, kind: 'resume', title: pin.title, company: '', revision: 1, versionId: pin.versionId, status: 'stored', createdAt: '', updatedAt: '' }, text, versionId: pin.versionId } }
const code = (value: unknown, expected: string) => !!value && typeof value === 'object' && 'code' in value && value.code === expected

test('structured resume and notes stay separate; clear legacy Markdown remains compatible', () => {
  const value = parseRewriteProposal(JSON.stringify({ resumeMarkdown: proposed, notes: ['补充说明不写入简历'] }))
  assert.equal(value.text, proposed); assert.equal(value.format, 'structured'); assert.deepEqual(value.notes, ['补充说明不写入简历'])
  assert.equal(parseRewriteProposal(proposed).text, proposed)
  const fenced = parseRewriteProposal(`下面是正文：\n\n\x60\x60\x60markdown\n${proposed}\x60\x60\x60\n\n请核对事实。`)
  assert.equal(fenced.text, proposed.trimEnd()); assert.ok(fenced.notes[0]?.includes('请核对事实'))
})
test('mixed commentary, broken JSON, empty/oversized/binary-like output are not treated as a resume', () => {
  for (const output of ['', null, '\u0000不可信', 'x'.repeat(200001), '{"resumeMarkdown":', `以下是修改建议：\n${proposed}`, `${proposed}\n## 修改说明\n建议突出贡献`, JSON.stringify({ changes: [{ text: proposed }] }), JSON.stringify({ resumeMarkdown: '建议多写指标', notes: [] })]) {
    const result = parseRewriteProposal(output); assert.equal(result.format, 'ambiguous'); assert.equal(result.text, null); assert.ok(result.reason)
  }
})
test('the review reads the exact historical resume version and checksum under the task owner', async () => {
  const service = new RewriteReviewReader(async (owner, id) => { assert.equal(owner, 'owner-A'); assert.equal(id, 'task-id'); return task() })
  const value = await service.get('owner-A', 'task-id', { readVersionText: async (id, kind, version, expected) => { assert.deepEqual([id, kind, version, expected], [pin.id, 'resume', pin.versionId, hash]); return original() } })
  assert.equal(value.resume.versionId, 'frozen-v1'); assert.equal(value.resume.text, text); assert.equal(value.proposal.text, proposed)
})
test('missing/ambiguous old pins and cross-owner tasks never guess a current resume', async () => {
  for (const mutate of [(value: TaskRow) => { value.input.sourcePins = [] }, (value: TaskRow) => { value.input.sourcePins = [pin, { ...pin, id: 'other' }] }, (value: TaskRow) => { value.input.sourcePins[0] = { ...pin, textSha256: '' } }]) {
    const value = task(); mutate(value); let reads = 0
    await assert.rejects(new RewriteReviewReader(async () => value).get('owner-A', 'task-id', { readVersionText: async () => { reads++; return original() } }), error => code(error, 'rewrite_source_unavailable'))
    assert.equal(reads, 0)
  }
  const value = task(); value.owner = 'owner-B'
  await assert.rejects(new RewriteReviewReader(async () => value).get('owner-A', 'task-id', { readVersionText: async () => original() }), error => code(error, 'not_found'))
})
test('a wrong/current version, changed bytes, or wrong document cannot become frozen original', async () => {
  for (const change of [(value: RagDocumentText) => { value.versionId = 'current-v2'; value.document.versionId = 'current-v2' }, (value: RagDocumentText) => { value.text += ' changed' }, (value: RagDocumentText) => { value.document.id = 'other' }]) {
    const value = original(); change(value)
    await assert.rejects(new RewriteReviewReader(async () => task()).get('owner-A', 'task-id', { readVersionText: async () => value }), error => code(error, 'rewrite_source_mismatch'))
  }
})
test('cancelled/interrupted tasks retain frozen source but do not expose partial output as approvable content', async () => {
  for (const status of ['cancelled', 'interrupted', 'failed', 'running'] as const) {
    const value = task(); value.status = status
    const result = await new RewriteReviewReader(async () => value).get('owner-A', 'task-id', { readVersionText: async () => original() })
    assert.equal(result.resume.text, text); assert.equal(result.proposal.text, null); assert.equal(result.status, status)
  }
})
