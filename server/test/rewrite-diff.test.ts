import assert from 'node:assert/strict'
import test from 'node:test'
import { composeRewriteDraft, createRewriteDiff } from '../../web/src/lib/rewriteReview.js'

function roundTrip(original: string, proposal: string) {
  const diff = createRewriteDiff(original, proposal)
  assert.equal(composeRewriteDraft(diff, new Set()), original, 'no selection must retain exact original bytes')
  assert.equal(composeRewriteDraft(diff, new Set(diff.changes.map(change => change.id))), proposal, 'explicitly adopting all hunks must reproduce the proposed text')
  return diff
}
test('line replacements are independently adopted and original text is the default', () => {
  const before = '# 合成姓名\n\n## 项目经历\n- 原始职责 A\n\n## 技能\n原始技能 B\n'
  const after = '# 合成姓名\n\n## 项目经历\n- 明确职责 A\n\n## 技能\n明确技能 B\n'
  const diff = roundTrip(before, after)
  assert.equal(diff.changes.length, 2)
  const first = diff.changes[0]!
  assert.equal(composeRewriteDraft(diff, new Set([first.id])), before.replace('- 原始职责 A', '- 明确职责 A'))
  assert.equal(composeRewriteDraft(diff, new Set(['stale-change-id'])), before)
})
test('insertions, deletions, repeated lines, CRLF, Unicode and trailing newlines round-trip exactly', () => {
  for (const [before, after] of [['', '新增\n'], ['删除\n', ''], ['甲\r\n乙😀\r\n', '甲\r\n新乙😀\r\n'], ['相同\n\n相同\n尾', '新增\n相同\n尾\n'], ['甲\n乙\n丙\n', '丙\n甲\n乙\n'], ['原文', '原文']]) roundTrip(before!, after!)
})
test('a long unrelated resume uses a bounded coarse group without truncating content', () => {
  const before = Array.from({ length: 7000 }, (_, index) => `原文行${index}\n`).join('')
  const after = Array.from({ length: 7000 }, (_, index) => `建议行${index}\n`).join('')
  const diff = roundTrip(before, after)
  assert.equal(diff.coarse, true)
  assert.equal(diff.changes.length, 1)
  assert.equal(diff.changes[0]!.before, before)
  assert.throws(() => createRewriteDiff('长'.repeat(200001), '建议'), /未截断/)
})
test('varied finite edit sequences preserve both original and proposed identities', () => {
  let seed = 42
  const random = (limit: number) => { seed = (seed * 1664525 + 1013904223) >>> 0; return seed % limit }
  for (let sample = 0; sample < 100; sample++) {
    const original = Array.from({ length: 8 + random(45) }, () => `记录${random(12)}\n`)
    const proposal = [...original]
    for (let edit = 0; edit < 10; edit++) proposal.splice(random(proposal.length + 1), random(3), ...Array.from({ length: random(3) }, () => `改写${random(20)}\n`))
    roundTrip(original.join(''), proposal.join(''))
  }
})

test('high-risk fact changes are called out next to the reversible suggestion', () => {
  const original = '2023年 甲公司 初级工程师，参与支付系统建设。\n'
  const proposed = '2024年 乙公司 高级工程师，主导支付系统建设。收入增加30%，节省20万元，精通Kubernetes。\n'
  const diff = roundTrip(original, proposed)
  const warnings = diff.changes[0]!.warnings.join('\n')
  for (const phrase of ['日期', '公司', '职级', '参与 → 主导', '30%', '20万元', '岗位要求']) assert.ok(warnings.includes(phrase), phrase)
  assert.deepEqual(roundTrip('梳理流程', '整理流程').changes[0]!.warnings, [])
})
