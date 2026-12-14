import assert from 'node:assert/strict'
import test from 'node:test'
import type { OpportunityDetail } from '../../shared/opportunities.js'
import { recommendationProfile, recallPatterns, resumeSkills } from '../src/opportunities/matches.js'
import { recommendationPage } from '../src/opportunities/recommendations.js'
import { opportunityQuerySchema } from '../src/opportunities/routes.js'

const now = Date.parse('2026-12-14T00:00:00Z'), date = new Date(now).toISOString()
const query = { page: 1, pageSize: 10 }
const job: OpportunityDetail = {
  id: 'A', sourceId: 'one', sourceName: '站点一', title: '用户运营专员', company: '示例公司', locations: ['杭州'], country: '中国',
  category: '市场', recruitmentType: 'social', employmentType: '', salary: '', experience: '2-4年', education: '',
  summary: '', sourceUrl: 'https://example.org', sourceLinkKind: 'detail', availability: 'active', revision: 1,
  postedAt: date, sourceUpdatedAt: null, fetchedAt: date, snapshotAt: null, firstSeenAt: date, lastSeenAt: date,
  updatedAt: date, bookmark: null, description: '用户运营', requirements: '电商、CRM、直播',
}

test('ranking highlights career goals, skills, evidence gaps and explicit experience without uploading text', () => {
  const profile = recommendationProfile('匿名 user@example.net 13800000000\n求职意向：用户运营\n3年工作经验，参与电子商务、CRM')
  const result = recommendationPage([{ ...job, id: 'B', experience: '5年以上' }, job], profile, query, false, now)
  assert.deepEqual(result.items.map(item => item.id), ['A', 'B'])
  const [first, second] = result.items.map(item => item.recommendation!)
  assert.deepEqual(first.matches, ['用户运营', '电商', 'CRM'])
  assert.match(first.checks.join(), /直播/)
  assert.match(second.checks.join(), /5 年/)
  assert.ok(first.points > second.points)
  assert.doesNotMatch(JSON.stringify([result, recallPatterns(profile)]), /匿名|example.net|13800000000/)
})

test('multi-source grouping keeps the best posting, preserves saved receipts and pages after ranking', () => {
  const profile = recommendationProfile('熟悉电商用户运营')
  const candidates = [{ ...job, id: 'B', sourceId: 'two', availability: 'unknown' as const }, job, { ...job, id: 'C', company: '其他' }]
  const result = recommendationPage(candidates, profile, { ...query, pageSize: 1 }, true, now)
  assert.equal(result.total, 2)
  assert.equal(result.items[0]?.id, 'A')
  assert.equal(result.items[0]?.alternatives?.[0]?.id, 'B')
  assert.equal(result.recommendation?.limited, true)
  assert.equal(recommendationPage(candidates, profile, { ...query, favoriteOnly: true }, false, now).total, 3)
  assert.equal(recommendationPage(candidates, profile, { ...query, pageSize: 1, page: 2 }, false, now).items[0]?.id, 'C')
})

test('aliases, role changes, narrow job titles and stale opportunities have distinct ranking signals', () => {
  assert.deepEqual(resumeSkills('JS K8s'), ['JavaScript', 'Kubernetes'])
  assert.ok(resumeSkills('销售 采购 会计 客服 运营 前端 后端 药学 司法 翻译 教研').length > 8)
  assert.equal(opportunityQuerySchema.safeParse({ focus: '任意文本' }).success, false)
  const profile = recommendationProfile('求职意向：珠宝鉴定师')
  assert.doesNotMatch(recallPatterns(profile).join(), /珠宝/)
  assert.equal(recommendationPage([{ ...job, title: '资深珠宝鉴定师' }], profile, query, false, now).total, 1)
  const pivot = recommendationProfile('销售', '教育与语言')
  const items = recommendationPage([{ ...job, title: '销售' }, { ...job, id: 'B', title: '教师' }], pivot, query, false, now).items
  assert.equal(items[0]?.id, 'B')
  assert.equal(recommendationPage([job], recommendationProfile('英语 Excel'), query, false, now).total, 0)
})
