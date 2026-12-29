import assert from 'node:assert/strict'
import test from 'node:test'
import type { OpportunityDetail } from '../../shared/opportunities.js'
import { recommendationProfile, recallPatterns, resumeSkills } from '../src/opportunities/matches.js'
import { recommendationPage } from '../src/opportunities/recommendations.js'
import { opportunityQuerySchema } from '../src/opportunities/routes.js'
import { compareYears, experienceYears } from '../../shared/experience-years.js'
import { evidenceRows } from '../../web/src/lib/evidence.js'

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

test('job evidence compares written durations, keeps the source and separates a shortfall from a match', () => {
  const resume = '2022 年毕业\n做过支付系统回归，有 3 年测试经验。'
  const rows = evidenceRows('经验：三年\n至少五年测试经验\n两至三年相关经验\n经验：两年以内', resume, [])
  assert.equal(rows.length, 4)
  assert.equal(rows[0]?.best?.text, resume.split('\n')[1])
  assert.match(rows[0]?.advice ?? '', /年限相符.*3 年/)
  assert.match(rows[1]?.advice ?? '', /低于.*5 年/)
  assert.match(rows[2]?.advice ?? '', /年限相符/)
  assert.match(rows[3]?.advice ?? '', /高于.*2 年/)
  const missing = evidenceRows('经验：三年', '2023年毕业，学制三年，年龄 23 岁。', [])[0]!
  assert.equal(missing.best, undefined)
  assert.match(missing.advice ?? '', /未找到明确/)
  const split = evidenceRows('至少3年测试经验', '负责支付平台测试\n工作年限：两年', [])[0]!
  assert.match(split.best?.text ?? '', /支付平台测试/)
  assert.equal(split.separate?.text, '工作年限：两年')
  assert.match(split.advice ?? '', /低于.*3 年/)
  const otherRole = evidenceRows('三年测试经验', '五年销售经验', [])[0]!
  assert.match(otherRole.advice ?? '', /单独核实该方向/)
  assert.doesNotMatch(otherRole.advice ?? '', /年限相符/)
  for (const requirement of ['1、经验基础：5年以上大数据、后端或AI产品测试经验', '5年以上数据库、后端或接口测试经验']) {
    assert.match(evidenceRows(requirement, resume, [])[0]?.advice ?? '', /低于岗位要求的 5 年/)
  }
  const test = evidenceRows('负责整机产品测试用例设计', '负责整机产品测试用例设计，参与联调。', [])[0]!
  assert.ok(test.best?.overlap.some(s => s.includes('测试用例')))
  assert.ok(!test.best?.overlap.some(s => s.startsWith('责整') || s.endsWith('测试用')))
  const tools = evidenceRows('使用 Python 和 SQL 维护自动化回归测试', '使用 python 和 sql 维护自动化回归测试', [])[0]!
  assert.deepEqual(tools.best?.overlap, ['Python', 'SQL', '维护自动化回归测试'])
  assert.equal(evidenceRows('掌握自动化', '自动驾驶', [])[0]?.best, undefined)
  assert.equal(evidenceRows('落实数据隐私与合规体系优化', '优化接口测试流程', [])[0]?.best, undefined)
  assert.equal(evidenceRows('负责整机测试', '整机测试', [])[0]?.best?.overlap[0], '整机测试')
})

test('catalog and evidence use the same numeric rules and avoid converting dates or ambiguous ranges to work history', () => {
  const tester = '求职意向：软件测试工程师\n用 Python 和 SQL 做数据分析和自动化回归测试。'
  assert.equal(recommendationProfile(tester).preferred[0], '测试与运维')
  assert.deepEqual(recommendationProfile(tester, '软件研发').preferred, ['软件研发'])
  const profile = recommendationProfile('求职意向：用户运营\n曾有两年运营经验，工作年限：３ 年')
  const results = recommendationPage([{ ...job, experience: '三至五年' }, { ...job, id: 'B', experience: '五年以上' }], profile, query, false, now)
  assert.ok(results.items[0]?.recommendation?.reasons.includes('达到标注的经验起点'))
  assert.match(results.items[1]?.recommendation?.checks.join() ?? '', /岗位经验起点 5 年，简历识别到 3 年/)
  for (const candidate of ['2023年工作经验', '学制三年', '2021-2024年', '3 年级', '工作经验：3-5 年', '年龄 30 岁', '毕业三年', '不到三年工作经验', '三年内的工作经历', '任职要求：五年工作经验']) {
    assert.equal(experienceYears(candidate, 'resume'), undefined, candidate)
  }
  for (const [text, n] of [['十年从业经验', 10], ['十二年工作经验', 12], ['两年半工作经验', 2.5], ['３年测试经验', 3], ['6 years experience', 6]] as const) {
    assert.equal(experienceYears(text, 'resume')?.min, n)
  }
  assert.equal(compareYears({ min: 5 }, experienceYears('三年以上工作经验', 'resume')!), 'uncertain')
  assert.equal(experienceYears('经验不限', 'field'), undefined)
  assert.equal(experienceYears('5-3 年', 'field'), undefined)
  assert.deepEqual(experienceYears('一年以上三年以下工作经验', 'requirement'), { min: 1, max: 3 })
})

test('an explicit career change excludes incidental tool matches and uses experience in the selected role', () => {
  const profile = recommendationProfile('求职意向：软件测试工程师\n5年销售经验。\n3年软件测试经验。用 Python、SQL、Excel 维护回归测试。')
  assert.deepEqual(profile.preferred, ['测试与运维'])
  assert.equal(profile.experience?.min, 3)
  assert.equal(recommendationProfile('求职意向：软件测试工程师\n5 年销售经验，3 年软件测试经验').experience?.min, 3)
  const candidates = ['财务分析师', '企业销售经理', '招聘经理', '物流分析员', 'QA Engineer', '金融软件测试工程师']
    .map((title, i) => ({ ...job, id: String(i), title, category: '', experience: '', description: '使用 Python 与 SQL',
      requirements: '5 年以上测试经验' }))
  const page = recommendationPage(candidates, profile, query, false, now)
  assert.deepEqual(page.items.map(item => item.title).sort(), ['QA Engineer', '金融软件测试工程师'])
  assert.ok(page.items.every(item => item.recommendation?.checks.some(check => check.includes('简历识别到 3 年'))))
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
