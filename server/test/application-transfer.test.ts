import assert from 'node:assert/strict'
import test from 'node:test'
import { z } from 'zod'
import type { Application } from '../../shared/contracts.js'
import { emptyApplicationTracking } from '../../shared/application-tracker.js'
import { ApplicationCsvError, applicationCsvMaxBytes, applicationTransferClientId, applicationTransferInput, decodeApplicationCsv, exportApplicationsCsv, guessApplicationCsvMapping, parseApplicationCsv, previewApplicationCsv, type ApplicationTransferInput } from '../../shared/application-transfer.js'
import { importApplicationRows, prepareApplicationImport, type ApplicationImportGateway } from '../../web/src/lib/applicationTransfer.js'
import { applicationFields, fieldText, invalidFields } from '../../web/src/lib/applicationFields.js'
import { ApiError } from '../../web/src/lib/api.js'

const one = '00000000-0000-4000-8000-000000000001'
function stored(id: string, input: ApplicationTransferInput): Application { return { ...input, id, origin: null, revision: 1, createdAt: '2026-12-03T00:00:00.000Z', updatedAt: '2026-12-03T00:00:00.000Z' } }
const preview = (text: string) => { const table = parseApplicationCsv(text); return previewApplicationCsv(table, guessApplicationCsvMapping(table.headers)) }

test('Chinese and English column names map to existing tracking, quoted multiline cells report physical rows', () => {
  const rows = preview('\uFEFF公司名称,Job Title,Status,投递日期,备注\r\n合成公司,开发,待二面,2026年12月3日,"第一行,保留逗号\n第二行"\r\n缺少岗位,,saved,,\r\n多列,开发,saved,,,额外\r\n')
  assert.equal(rows[0]?.line, 2)
  assert.equal(rows[0]?.payload?.tracking.progress, 'second_interview')
  assert.equal(rows[0]?.payload?.status, 'interview')
  assert.equal(rows[0]?.payload?.notes, '第一行,保留逗号\n第二行')
  assert.equal(rows[0]?.warnings.length, 1)
  assert.equal(rows[1]?.line, 4)
  assert.ok(rows[1]?.errors.some(error => error.includes('岗位不能为空')))
  assert.equal(rows[2]?.line, 5)
  assert.ok(rows[2]?.errors.some(error => error.includes('列数')))
  assert.equal(parseApplicationCsv('company;role\na;b').delimiter, ';')
  assert.equal(parseApplicationCsv('公司\t岗位\na\tb').delimiter, '\t')
})

test('unsupported stages, bad dates, unsafe links and oversized cells are rejected before writing', () => {
  assert.ok(preview('公司,岗位,截止日期\na,b,2026-02-30')[0]?.errors.some(error => error.includes('截止日期')))
  assert.ok(preview('公司,岗位,进度\na,b,自动取得Offer')[0]?.errors.some(error => error.includes('进度')))
  assert.ok(preview('公司,岗位,投递链接\na,b,javascript:alert(1)')[0]?.errors.some(error => error.includes('HTTP')))
  assert.ok(preview('公司,岗位,投递链接\na,b,https:example.invalid')[0]?.errors.some(error => error.includes('HTTP')))
  assert.ok(preview('公司,岗位,投递链接\na,b,https://user:password@example.invalid')[0]?.errors.length)
  assert.ok(preview(`公司,岗位\n${'字'.repeat(121)},b`)[0]?.errors.some(error => error.includes('120')))
  assert.ok(preview('公司,岗位,备注\na,b,\u0000')[0]?.errors.some(error => error.includes('空字符')))
  assert.throws(() => parseApplicationCsv('公司,岗位\na,"未关闭'), ApplicationCsvError)
  assert.throws(() => parseApplicationCsv('公司,岗位\n' + 'a,b\n'.repeat(1001)), /1000/)
  assert.throws(() => parseApplicationCsv(Array.from({ length: 101 }, (_, index) => `列${index}`).join(',')), /100 列/)
  assert.throws(() => parseApplicationCsv('x'.repeat(applicationCsvMaxBytes + 1)), /5 MiB/)
})

test('CSV backup is UTF-8 BOM and round-trips Chinese, timestamps, date-only fields, arrays and formula-like notes', () => {
  const input: ApplicationTransferInput = { company: '=合成公司', role: "'=原始文字", status: 'interview', notes: ' \t=HYPERLINK("https://example.invalid","仅文字")\r\n中文备注，原样保留', nextAt: '2026-12-04T08:09:10.000Z', tracking: {
    ...emptyApplicationTracking('interview'), progress: 'hr_interview', recruitmentType: '校招', locations: ['北京,中国', '上海', '上海'],
    withdrawalReason: '工作地点', interviewReview: '真实面试\n复盘', industry: '技术', cohort: '2027届', education: '本科', salary: '-20k', examPolicy: 'exempt',
    opensOn: '2026-12-01', deadlineOn: '2026-12-31', deadlineNote: '原文：12 月底截止',
    appliedAt: '2026-12-01T00:00:00.000Z', assessmentAt: '2026-12-02T01:00:00.000Z', writtenAt: '2026-12-03T02:00:00.000Z',
    firstInterviewAt: '2026-12-04T03:00:00.000Z', secondInterviewAt: '2026-12-05T04:00:00.000Z', hrInterviewAt: '2026-12-06T05:00:00.000Z',
    applyUrl: 'https://example.invalid/apply', announcementUrl: 'https://example.invalid/notice', jdText: '# 仅文字\n<script>不执行</script>',
  } }
  const original = stored(one, input), csv = exportApplicationsCsv([original])
  assert.equal(csv.charCodeAt(0), 0xfeff)
  assert.ok(csv.includes("'=合成公司"))
  const rows = preview(csv)
  assert.deepEqual(rows[0]?.errors, [])
  assert.equal(rows[0]?.recordId, one)
  assert.deepEqual(rows[0]?.payload, applicationTransferInput(original))
  assert.equal(decodeApplicationCsv(new TextEncoder().encode(csv).buffer).text.includes('中文备注'), true)
  const legacy = decodeApplicationCsv(Uint8Array.from([0xb9, 0xab, 0xcb, 0xbe, 0x2c, 0xb8, 0xda, 0xce, 0xbb, 0x0a, 0x41, 0x2c, 0x42]).buffer)
  assert.equal(legacy.encoding, 'gb18030'); assert.deepEqual(parseApplicationCsv(legacy.text).headers, ['公司', '岗位'])
})

test('date-only deadlines stay literal, local date-time conversion is explicit and identities survive a timezone change', async () => {
  const before = process.env.TZ
  try {
    const csv = '公司,岗位,截止日期,一面时间\n合成公司,开发,2026/12/31,2026-12-03 09:30'
    process.env.TZ = 'Asia/Shanghai'; const china = preview(csv)[0]
    process.env.TZ = 'America/Los_Angeles'; const america = preview(csv)[0]
    assert.ok(china?.payload && america?.payload)
    assert.equal(china.payload.tracking.deadlineOn, '2026-12-31')
    assert.equal(america.payload.tracking.deadlineOn, '2026-12-31')
    assert.notEqual(china.payload.tracking.firstInterviewAt, america.payload.tracking.firstInterviewAt)
    assert.equal(await applicationTransferClientId('synthetic-owner', china), await applicationTransferClientId('synthetic-owner', america))
  } finally { if (before === undefined) delete process.env.TZ; else process.env.TZ = before }
})

test('stable IDs deduplicate repeated rows while explicit record identities retain separate applications', async () => {
  const table = parseApplicationCsv('记录ID,公司,岗位\n,合成公司,开发\n,合成公司,开发\n来源甲,合成公司,开发\n来源乙,合成公司,开发')
  const rows = await prepareApplicationImport(table, guessApplicationCsvMapping(table.headers), 'owner-a', [])
  assert.equal(rows[0]?.state, 'pending'); assert.equal(rows[1]?.state, 'duplicate')
  assert.equal(z.uuid().safeParse(rows[0]?.clientId).success, true)
  assert.notEqual(rows[2]?.clientId, rows[3]?.clientId)
  const again = await prepareApplicationImport(table, guessApplicationCsvMapping(table.headers), 'owner-a', [])
  assert.equal(rows[0]?.clientId, again[0]?.clientId)
  const another = await prepareApplicationImport(table, guessApplicationCsvMapping(table.headers), 'owner-b', [])
  assert.notEqual(rows[0]?.clientId, another[0]?.clientId)
  const otherContent = parseApplicationCsv('记录ID,公司,岗位\n来源甲,另一合成公司,开发')
  assert.notEqual(rows[2]?.clientId, (await prepareApplicationImport(otherContent, guessApplicationCsvMapping(otherContent.headers), 'owner-a', []))[0]?.clientId)
  const conflicts = parseApplicationCsv(`记录ID,公司,岗位\n${one},甲,开发\n${one},乙,开发`)
  assert.ok((await prepareApplicationImport(conflicts, guessApplicationCsvMapping(conflicts.headers), 'owner-a', [])).every(row => row.state === 'invalid'))
})

test('a committed request with a lost response is reconciled before retry; partial success never creates duplicates', async () => {
  const table = parseApplicationCsv('公司,岗位\n合成甲,开发\n合成乙,测试'), rows = await prepareApplicationImport(table, guessApplicationCsvMapping(table.headers), 'owner-a', [])
  const database = new Map<string, Application>(); let writes = 0, loseFirstResponse = true
  const gateway: ApplicationImportGateway = {
    list: async () => [...database.values()],
    save: async (input, id) => { writes++; const row = database.get(id) ?? stored(id, input); database.set(id, row); if (loseFirstResponse) { loseFirstResponse = false; throw new TypeError('synthetic lost response') }; return row },
  }
  const options = { owner: 'owner-a', ownerNow: () => 'owner-a', signal: new AbortController().signal, gateway, onRecords: () => {}, onSaved: () => {} }
  assert.equal((await importApplicationRows(rows, options)).stopped, true)
  assert.equal(rows[0]?.state, 'unknown'); assert.equal(rows[1]?.state, 'pending'); assert.equal(writes, 1)
  assert.equal((await importApplicationRows(rows, options)).stopped, false)
  assert.equal(rows[0]?.state, 'existing'); assert.equal(rows[1]?.state, 'succeeded'); assert.equal(database.size, 2); assert.equal(writes, 2)
  await importApplicationRows(rows, options); assert.equal(writes, 2)
})

test('cancel and account changes stop future writes, and validation errors keep their row for explicit retry', async () => {
  const table = parseApplicationCsv('公司,岗位\n合成甲,开发\n合成乙,测试'), mapping = guessApplicationCsvMapping(table.headers)
  const rows = await prepareApplicationImport(table, mapping, 'owner-a', []), controller = new AbortController(); let writes = 0
  const gateway: ApplicationImportGateway = { list: async () => [], save: async (input, id) => { writes++; controller.abort(); return stored(id, input) } }
  const options = { owner: 'owner-a', ownerNow: () => 'owner-a', signal: controller.signal, gateway, onRecords: () => {}, onSaved: () => {} }
  assert.equal((await importApplicationRows(rows, options)).stopped, true); assert.equal(writes, 1); assert.equal(rows[0]?.state, 'succeeded'); assert.equal(rows[1]?.state, 'pending')
  const fresh = await prepareApplicationImport(table, mapping, 'owner-a', []); writes = 0
  await importApplicationRows(fresh, { ...options, signal: new AbortController().signal, ownerNow: () => 'owner-b' }); assert.equal(writes, 0)
  await importApplicationRows(fresh, { ...options, signal: new AbortController().signal, gateway: { list: async () => [], save: async () => { throw new ApiError('invalid_input', 422, '合成坏行') } } })
  assert.ok(fresh.every(row => row.state === 'failed' && row.message === '合成坏行'))
})

test('job form preparation is explicit, drops ambiguous fields and uses the extension validation rules', () => {
  const fields = applicationFields('姓名：林晓\n邮箱：a@example.test\n邮箱：b@example.test\n证件号：123456\n**手机号**：13800000000\n自我介绍：密码 123456', '质量工程师')
  assert.equal(fieldText(fields), '')
  const byName = (name: string) => fields.find(f => f.label === name)!
  assert.equal(byName('邮箱').value, '')
  assert.equal(byName('自我介绍').value, '')
  byName('姓名').selected = true
  byName('应聘职位').selected = true
  assert.equal(fieldText(fields), '姓名：林晓\n应聘职位：质量工程师')
  assert.equal(invalidFields(fields).length, 0)
  byName('手机').selected = true
  byName('手机').value = 'abc'
  assert.deepEqual(invalidFields(fields), ['手机'])
})
