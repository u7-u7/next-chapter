import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { careerPages } from './catalog'
import { emptyGoal, emptyProfile, goalDraft, mergeProfileRevision, profileDraft, splitTags, validateGoal, validateProfile } from './forms'
import { careerError, displayCount, latestRead } from './state'
import { fixture, flush } from '../../test-utils/vueFixture'
import * as vue from 'vue'
import axios from 'axios'
import { createCareerScopeGuard, CareerScopeChangedError } from './scope'
import type { CareerGoal, CareerProfile } from '../../types/career'

const savedProfile: CareerProfile = { ...emptyProfile(), id: 'profile-test', display_name: '测试用户', revision: 3, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' }
const savedGoal: CareerGoal = { ...emptyGoal(), id: 'goal-test', title: '测试目标', target_role: '测试岗位', revision: 2, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' }
const success = <T>(data: T) => ({ success: true, data })
function deferred<T>() { let resolve!: (value: T) => void; let reject!: (reason: unknown) => void; const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej }); return { promise, resolve, reject } }
const tokenFor = (user = 'user-test', tenant = 1, issued = 1) => `test.${Buffer.from(JSON.stringify({ user_id: user, tenant_id: tenant, type: 'access', iat: issued })).toString('base64url')}.signature`
function scopedFixture(t: Parameters<typeof fixture>[0]) {
  const values = new Map<string, string>([
    ['weknora_user', JSON.stringify({ id: 'user-test', tenant_id: 1 })],
    ['weknora_tenant', JSON.stringify({ id: 1 })], ['weknora_token', tokenFor()],
  ])
  const storage = { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => { values.set(key, value) }, removeItem: (key: string) => { values.delete(key) } }
  const f = fixture(t, storage)
  const auth = vue.reactive({ currentUserId: 'user-test', effectiveTenantId: 1, token: tokenFor() })
  const scopeComposable = f.evaluate(readFileSync(new URL('./useCareerScope.ts', import.meta.url), 'utf8'), { vue, '@/stores/auth': { useAuthStore: () => auth }, './scope': { createCareerScopeGuard } })
  return { ...f, storage, auth, scopeComposable }
}
function setup(t: Parameters<typeof fixture>[0], overrides: Record<string, unknown> = {}) {
  const f = scopedFixture(t)
  let leave: (() => boolean) | undefined
  Object.assign(f.window, { confirm: () => true })
  const api = {
    getCareerProfile: async () => success(null),
    listCareerGoals: async () => ({ ...success([]), total: 0 }),
    saveCareerProfile: async () => success(savedProfile),
    createCareerGoal: async () => success(savedGoal),
    updateCareerGoal: async () => success(savedGoal),
    deleteCareerGoal: async () => ({ success: true }),
    ...overrides,
  }
  const component = f.component(new URL('./CareerProfile.vue', import.meta.url), {
    '@/api/career': api,
    './useCareerScope': f.scopeComposable,
    'vue-router': { onBeforeRouteLeave: (callback: () => boolean) => { leave = callback } },
  })
  return { ...f, ...component, leave: () => leave?.() }
}

test('all fifteen authenticated route IDs are represented exactly once', () => {
  assert.deepEqual(careerPages.map(p => p.id), ['dashboard', 'profile', 'resumes', 'resume-analysis', 'resume-editor', 'jobs', 'match', 'interview', 'roadmap', 'progress', 'applications', 'knowledge', 'memory', 'evaluation', 'settings'])
  const router = readFileSync(new URL('../../router/career.ts', import.meta.url), 'utf8')
  assert.match(router, /requiresAuth: true/)
  assert.match(router, /requiresInit: true/)
  assert.match(router, /careerPages\.map/)
})

test('validation uses Unicode character limits and strips ownership/metadata from drafts', () => {
  assert.equal(validateProfile({ ...emptyProfile(), display_name: '𠮷'.repeat(80) }), null)
  assert.match(validateProfile({ ...emptyProfile(), display_name: '𠮷'.repeat(81) })!, /80/)
  assert.match(validateProfile({ ...emptyProfile(), graduation_year: 2026.5 })!, /整数/)
  assert.equal(validateProfile({ ...emptyProfile(), graduation_year: null }), null)
  assert.match(validateProfile({ ...emptyProfile(), skills: Array(51).fill('技能') })!, /50/)
  assert.deepEqual(splitTags(' Vue， TypeScript,\n Go '), ['Vue', 'TypeScript', 'Go'])
  assert.equal('id' in profileDraft(savedProfile), false)
  assert.equal('created_at' in goalDraft(savedGoal), false)
  assert.equal(profileDraft(savedProfile).expected_revision, 3)
})

test('goal dates reject normalized invalid calendar days and require actual titles/roles', () => {
  assert.match(validateGoal(emptyGoal())!, /目标名称/)
  assert.match(validateGoal({ ...goalDraft(savedGoal), target_date: '2026-02-30' })!, /有效/)
  assert.equal(validateGoal({ ...goalDraft(savedGoal), target_date: '2028-02-29' }), null)
  assert.equal(validateGoal({ ...goalDraft(savedGoal), target_date: null }), null)
  assert.match(validateGoal({ ...goalDraft(savedGoal), target_date: '0000-01-01' })!, /有效/)
})

test('unsupported counts remain unavailable, and errors are safe and conflict-specific', () => {
  assert.equal(displayCount(null), '待接入')
  assert.equal(displayCount(0), '0')
  assert.match(careerError({ status: 409 }), /草稿仍保留/)
  assert.match(careerError({ error: { code: 1005 } }), /其他页面/)
  assert.equal(careerError({ message: 'private raw resume text' }).includes('private'), false)
})

test('latest-read guard aborts previous requests and invalidates responses after unmount', () => {
  const reads = latestRead(); const first = reads.start(); const second = reads.start()
  assert.equal(first.signal.aborted, true); assert.equal(first.isCurrent(), false); assert.equal(second.isCurrent(), true)
  reads.cancel(); assert.equal(second.signal.aborted, true); assert.equal(second.isCurrent(), false)
})

test('empty API data renders editable empty state, not synthetic profile or goals', async t => {
  const { vm } = setup(t); await flush()
  assert.equal(vm.profile, null); assert.equal(vm.profileLoaded, true); assert.equal(vm.profileLoading, false)
  assert.equal(vm.goals.length, 0); assert.equal(vm.total, 0); assert.equal(vm.profileDirty, false)
})

test('profile save preserves expected revision, blocks duplicate clicks, and only acknowledges API success', async t => {
  const pending = deferred<ReturnType<typeof success<CareerProfile>>>()
  const calls: unknown[] = []
  const { vm, leave } = setup(t, { getCareerProfile: async () => success(savedProfile), saveCareerProfile: (_scope: unknown, body: unknown) => { calls.push(body); return pending.promise } })
  await flush(); vm.draft.display_name = '新称呼'; const saving = vm.saveProfile(); await vm.saveProfile()
  assert.equal(calls.length, 1); assert.equal((calls[0] as any).expected_revision, 3); assert.equal(vm.profileFeedback, ''); assert.equal(leave(), false)
  pending.resolve(success({ ...savedProfile, display_name: '新称呼', revision: 4 })); await saving
  assert.match(vm.profileFeedback, /版本 4/); assert.equal(vm.profileDirty, false)
})

test('profile conflict retains draft and cancel restores saved data without a write', async t => {
  let writes = 0
  const { vm } = setup(t, { getCareerProfile: async () => success(savedProfile), saveCareerProfile: async () => { writes++; throw { status: 409 } } })
  await flush(); vm.draft.display_name = '未保存称呼'; await vm.saveProfile()
  assert.equal(vm.draft.display_name, '未保存称呼'); assert.match(vm.profileWriteError, /草稿仍保留/); assert.equal(vm.profile.revision, 3)
  vm.cancelProfile(); assert.equal(vm.draft.display_name, savedProfile.display_name); assert.equal(vm.profileDirty, false); assert.equal(writes, 1)
})

test('profile comparison preserves independent fields and keeps skill lists together', () => {
  const base = { ...emptyProfile(), city: '原城市', skills: ['Go'] }
  const local = { ...base, display_name: '我的称呼', skills: ['Go', 'Vue'] }
  const server = { ...base, expected_revision: 1, city: '新城市', skills: ['Go', 'SQL'] }
  const preview = mergeProfileRevision(base, local, server, {})
  assert.deepEqual(preview.conflicts.map(({ field }) => field), ['skills'])
  const chosen = mergeProfileRevision(base, local, server, { skills: 'local' })
  assert.deepEqual(chosen.value, { ...server, display_name: local.display_name, skills: local.skills })
})

test('profile conflict requires a choice, applies locally and saves against the checked revision', async t => {
  let server = { ...savedProfile, city: '本来城市', skills: ['SQL, PostgreSQL'] }
  const sent: number[] = []
  const { vm } = setup(t, {
    getCareerProfile: async () => success(server),
    saveCareerProfile: async (_scope: unknown, body: ReturnType<typeof profileDraft>) => {
      sent.push(body.expected_revision)
      if (body.expected_revision !== server.revision) throw { status: 409 }
      server = { ...server, ...body, revision: server.revision + 1 }
      return success(server)
    },
  })
  await flush()
  assert.equal(vm.profileDirty, false)
  vm.draft.city = '本地城市'
  vm.draft.display_name = '保留称呼'
  server = { ...server, revision: 4, city: '服务端城市', education_level: '另一个页面填写' }
  await vm.saveProfile()
  assert.match(vm.profileWriteError, /草稿仍保留/)
  await vm.checkProfileRevision()
  assert.equal(vm.checkedProfile.revision, 4)
  assert.equal(vm.comparison.conflicts.length, 1)
  assert.equal(vm.canApplyComparison, false)
  vm.applyProfileRevision()
  await vm.saveProfile()
  assert.deepEqual(sent, [3])
  assert.equal(vm.draft.city, '本地城市')
  assert.equal(vm.profile.revision, 3)
  vm.profileChoices.city = 'latest'
  vm.applyProfileRevision()
  assert.equal(vm.draft.city, '服务端城市')
  assert.equal(vm.draft.display_name, '保留称呼')
  assert.equal(vm.draft.education_level, '另一个页面填写')
  assert.equal(vm.profile.revision, 4)
  assert.deepEqual(sent, [3])
  await vm.saveProfile()
  assert.deepEqual(sent, [3, 4])
  assert.equal(vm.profile.revision, 5)
  assert.deepEqual(Array.from(server.skills), ['SQL, PostgreSQL'])
})

test('switching workspaces erases both the profile draft and the in-flight comparison', async t => {
  const newer = deferred<ReturnType<typeof success<CareerProfile>>>()
  let calls = 0, signal: AbortSignal | undefined
  const { vm, auth } = setup(t, { getCareerProfile: async (_scope: unknown, request: AbortSignal) => {
    if (++calls === 1) return success(savedProfile)
    signal = request
    return newer.promise
  } })
  await flush()
  vm.draft.city = '加在空间 A 的草稿'
  const checking = vm.checkProfileRevision()
  auth.effectiveTenantId = 2
  await flush()
  newer.resolve(success({ ...savedProfile, city: '旧空间服务端正文', revision: 4 }))
  await checking
  assert.equal(signal?.aborted, true)
  assert.equal(vm.scopeChanged, true)
  assert.equal(vm.checkedProfile, null)
  assert.equal(vm.draft.city, '')
  assert.equal(vm.profile, null)
  assert.equal(vm.profileChecking, false)
})

test('read failures are not empty success and retry clears error only with successful read', async t => {
  let fail = true
  const { vm } = setup(t, { getCareerProfile: async () => { if (fail) throw { status: 503 }; return success(null) } })
  await flush(); assert.equal(vm.profileLoaded, false); assert.match(vm.profileError, /服务/)
  fail = false; await vm.loadProfile(); assert.equal(vm.profileLoaded, true); assert.equal(vm.profileError, '')
})

test('goal editor cancel and dirty-navigation choices never call mutation APIs', async t => {
  let writes = 0
  const f = setup(t, { createCareerGoal: async () => { writes++; return success(savedGoal) } }); await flush()
  f.vm.openGoal(); f.vm.goalForm.title = '草稿'; Object.assign(f.window, { confirm: () => false })
  assert.equal(f.leave(), false); f.vm.cancelGoal(); assert.equal(f.vm.editorOpen, true)
  Object.assign(f.window, { confirm: () => true }); f.vm.cancelGoal(); assert.equal(f.vm.editorOpen, false); assert.equal(writes, 0); assert.equal(f.leave(), true)
})

test('goal create validates inputs, guards double submit and refreshes actual list', async t => {
  const pending = deferred<ReturnType<typeof success<CareerGoal>>>()
  let writes = 0; let reads = 0
  const { vm } = setup(t, { createCareerGoal: () => { writes++; return pending.promise }, listCareerGoals: async () => { reads++; return { ...success(reads > 1 ? [savedGoal] : []), total: reads > 1 ? 1 : 0 } } })
  await flush(); vm.openGoal(); await vm.saveGoal(); assert.equal(writes, 0); assert.match(vm.goalWriteError, /目标名称/)
  Object.assign(vm.goalForm, goalDraft(savedGoal)); const saving = vm.saveGoal(); await vm.saveGoal(); assert.equal(writes, 1)
  vm.cancelGoal(); assert.equal(vm.editorOpen, true)
  pending.resolve(success(savedGoal)); await saving; assert.equal(vm.editorOpen, false); assert.equal(vm.total, 1); assert.equal(vm.goals[0].id, savedGoal.id)
})

test('goal update includes optimistic revision and preserves draft on conflict', async t => {
  let body: any
  const { vm } = setup(t, { updateCareerGoal: async (_scope: unknown, _id: string, value: unknown) => { body = value; throw { status: 409 } } })
  await flush(); vm.openGoal(savedGoal); vm.goalForm.title = '修改的目标'; await vm.saveGoal()
  assert.equal(body.expected_revision, 2); assert.equal(vm.goalForm.title, '修改的目标'); assert.equal(vm.editorOpen, true); assert.match(vm.goalWriteError, /草稿仍保留/)
})

test('delete requires explicit confirmation; cancel is non-mutating; pending deletion cannot be dismissed', async t => {
  const pending = deferred<{ success: boolean }>(); const calls: unknown[][] = []
  const { vm } = setup(t, { deleteCareerGoal: (_scope: unknown, id: string, revision: number) => { calls.push([id, revision]); return pending.promise } })
  await flush(); vm.confirmDelete(savedGoal); vm.cancelDelete(); assert.equal(vm.pendingDelete, null); assert.equal(calls.length, 0)
  vm.confirmDelete(savedGoal); const removing = vm.removeGoal(); await vm.removeGoal(); vm.cancelDelete()
  assert.equal(calls.length, 1); assert.deepEqual(calls[0], [savedGoal.id, 2]); assert.equal(vm.pendingDelete.id, savedGoal.id)
  pending.resolve({ success: true }); await removing; assert.equal(vm.pendingDelete, null); assert.match(vm.goalFeedback, /已删除/)
})

test('unmount aborts pending reads and suppresses late response state changes', async t => {
  const pending = deferred<ReturnType<typeof success<CareerProfile | null>>>()
  let signal: AbortSignal | undefined
  const { vm, close } = setup(t, { getCareerProfile: (_scope: unknown, value: AbortSignal) => { signal = value; return pending.promise } })
  close(); assert.equal(signal?.aborted, true); pending.resolve(success(savedProfile)); await flush(); assert.equal(vm.profile, null)
})

test('keyboard and planned-surface wiring is explicit (static coverage, not browser E2E)', () => {
  const profile = readFileSync(new URL('./CareerProfile.vue', import.meta.url), 'utf8')
  const layout = readFileSync(new URL('./CareerLayout.vue', import.meta.url), 'utf8')
  const planned = readFileSync(new URL('./CareerPlanned.vue', import.meta.url), 'utf8')
  assert.match(profile, /@keydown\.esc\.stop\.prevent="cancelGoal"/)
  assert.match(profile, /:close-on-esc-keydown="!deleting"/)
  assert.match(layout, /aria-expanded="menuOpen"/)
  assert.match(layout, /career-skip/)
  assert.match(planned, /规划原型 · 未实现/)
  assert.match(planned, /<t-button disabled/)
})

test('API adapter uses native authenticated client, exact contract URLs, revisions and abortable reads', async t => {
  const f = scopedFixture(t); const scope = createCareerScopeGuard(f.storage, () => {}); const calls: { method: string; args: any[] }[] = []
  const client = Object.fromEntries(['get', 'post', 'put', 'del'].map(method => [method, (...args: any[]) => { calls.push({ method, args }); return Promise.resolve({ success: true, data: null }) }]))
  const api = f.evaluate(readFileSync(new URL('../../api/career.ts', import.meta.url), 'utf8'), { '@/utils/request': client, axios })
  const controller = new AbortController()
  await api.getCareerProfile(scope, controller.signal); await api.getCareerDashboard(scope, controller.signal); await api.getCareerCapabilities(scope, controller.signal)
  await api.listCareerGoals(scope, 50, controller.signal); await api.saveCareerProfile(scope, emptyProfile()); await api.createCareerGoal(scope, goalDraft(savedGoal))
  await api.updateCareerGoal(scope, 'goal/test', { ...goalDraft(savedGoal), expected_revision: 2 }); await api.deleteCareerGoal(scope, 'goal/test', 2)
  assert.equal(calls[0]?.args[0], '/api/v1/career/profile'); assert.equal(calls[0]?.args[1].signal, controller.signal)
  assert.equal(calls[3]?.args[0], '/api/v1/career/goals?limit=50&offset=50')
  assert.equal(calls[4]?.method, 'put'); assert.equal(calls[4]?.args[1].expected_revision, 0)
  assert.equal(calls[5]?.method, 'post'); assert.equal(calls[6]?.args[0], '/api/v1/career/goals/goal%2Ftest')
  assert.equal(calls[7]?.args[0], '/api/v1/career/goals/goal%2Ftest?expected_revision=2')
  for (const call of calls) {
    assert.doesNotMatch(JSON.stringify(call.args), /tenant_id|subject_id|owner_id/)
    const config = call.args[call.method === 'get' ? 1 : 2]
    assert.equal(config.assertCurrentContext, scope.assertCurrent)
    assert.equal(typeof config.transformRequest[0], 'function')
  }
})

test('failed delete retains confirmation and never reports success', async t => {
  const { vm } = setup(t, { deleteCareerGoal: async () => { throw { status: 409 } } })
  await flush(); vm.confirmDelete(savedGoal); await vm.removeGoal()
  assert.equal(vm.pendingDelete.id, savedGoal.id); assert.equal(vm.deleting, false); assert.equal(vm.goalFeedback, ''); assert.match(vm.deleteError, /删除尚未完成/)
})

test('dashboard uses real response counts, retains null metrics and renders read failure distinctly', async t => {
  const f = scopedFixture(t)
  let fail = false
  const { vm } = f.component(new URL('./CareerDashboard.vue', import.meta.url), { './useCareerScope': f.scopeComposable, '@/api/career': { getCareerDashboard: async () => {
    if (fail) throw { status: 503 }
    return success({ profile_exists: false, goal_count: 0, active_goal_count: 0, resume_count: null, application_count: null, completed_interview_count: null, learning_checkin_count: null })
  } } })
  await flush(); assert.equal(vm.metrics[0].value, '0'); assert.equal(vm.metrics[2].value, '待接入'); assert.equal(vm.data.profile_exists, false)
  fail = true; await vm.load(); assert.equal(vm.data, null); assert.equal(vm.metrics.length, 0); assert.match(vm.error, /服务/)
})

test('same-revision tenant change before profile save fails closed and erases private drafts', async t => {
  let writes = 0
  const { vm, storage } = setup(t, { getCareerProfile: async () => success(savedProfile), saveCareerProfile: async () => { writes++; return success(savedProfile) } })
  await flush(); vm.draft.display_name = '仅属于空间 A 的草稿'; vm.skillText = '私有技能'
  storage.setItem('weknora_selected_tenant_id', '2'); await vm.saveProfile()
  assert.equal(writes, 0); assert.equal(vm.scopeChanged, true); assert.equal(vm.profile, null); assert.equal(vm.draft.display_name, ''); assert.equal(vm.skillText, ''); assert.equal(vm.profileLoaded, false)
  storage.removeItem('weknora_selected_tenant_id'); await vm.loadProfile(); assert.equal(vm.profile, null)
})

test('new goal draft is not sent after account transition before storage event arrives', async t => {
  let writes = 0
  const { vm, storage } = setup(t, { createCareerGoal: async () => { writes++; return success(savedGoal) } })
  await flush(); vm.openGoal(); Object.assign(vm.goalForm, goalDraft(savedGoal)); storage.setItem('weknora_token', tokenFor('other-user')); await vm.saveGoal()
  assert.equal(writes, 0); assert.equal(vm.scopeChanged, true); assert.equal(vm.goalForm.title, ''); assert.equal(vm.editorOpen, false)
})

test('own-tab auth-store changes clear private data even when native navigation is canceled', async t => {
  const { vm, auth } = setup(t, { getCareerProfile: async () => success(savedProfile), listCareerGoals: async () => ({ ...success([savedGoal]), total: 1 }) })
  await flush(); vm.confirmDelete(savedGoal); auth.effectiveTenantId = 2; await flush()
  assert.equal(vm.scopeChanged, true); assert.equal(vm.profile, null); assert.equal(vm.goals.length, 0); assert.equal(vm.pendingDelete, null)
})

test('cross-tab storage transition immediately clears private data and dialogs', async t => {
  const { vm, window, storage } = setup(t, { getCareerProfile: async () => success(savedProfile) })
  await flush(); vm.openGoal(savedGoal); vm.confirmDelete(savedGoal); storage.setItem('weknora_selected_tenant_id', '2')
  window.dispatchEvent(Object.assign(new Event('storage'), { key: 'weknora_selected_tenant_id', oldValue: null, newValue: '2' }))
  assert.equal(vm.scopeChanged, true); assert.equal(vm.profile, null); assert.equal(vm.pendingDelete, null); assert.equal(vm.goalForm.title, '')
})

test('scope change during pending GET suppresses old data without empty-success fallback', async t => {
  const pending = deferred<ReturnType<typeof success<CareerProfile>>>()
  const { vm, storage } = setup(t, { getCareerProfile: () => pending.promise })
  storage.setItem('weknora_selected_tenant_id', '2'); pending.resolve(success(savedProfile)); await flush()
  assert.equal(vm.scopeChanged, true); assert.equal(vm.profile, null); assert.equal(vm.profileLoaded, false); assert.equal(vm.profileFeedback, '')
})

test('scope change during pending write suppresses old data and success acknowledgement', async t => {
  const pending = deferred<ReturnType<typeof success<CareerProfile>>>()
  const { vm, storage } = setup(t, { getCareerProfile: async () => success(savedProfile), saveCareerProfile: () => pending.promise })
  await flush(); vm.draft.display_name = '空间 A 草稿'; const saving = vm.saveProfile()
  storage.setItem('weknora_selected_tenant_id', '2'); pending.resolve(success({ ...savedProfile, revision: 4 })); await saving
  assert.equal(vm.scopeChanged, true); assert.equal(vm.profile, null); assert.equal(vm.profileFeedback, ''); assert.equal(vm.profileSaving, false)
})

test('same-scope token refresh is allowed; logout and A-to-B-to-A transitions latch closed', async t => {
  const { storage } = scopedFixture(t); let invalidations = 0
  const scope = createCareerScopeGuard(storage, () => { invalidations++ })
  const rotated = tokenFor('user-test', 1, 2); storage.setItem('weknora_token', rotated)
  scope.observeStorage({ key: 'weknora_token', oldValue: tokenFor(), newValue: rotated })
  assert.equal(scope.ensureCurrent(), true); assert.equal(invalidations, 0)
  scope.observeStorage({ key: 'weknora_selected_tenant_id', oldValue: null, newValue: '2' })
  assert.equal(scope.ensureCurrent(), false); assert.equal(invalidations, 1)
  const loggedOut = createCareerScopeGuard(storage, () => {}); storage.removeItem('weknora_token'); assert.equal(loggedOut.ensureCurrent(), false)
})

test('home-less web user with a valid active workspace remains supported', async t => {
  const { storage } = scopedFixture(t)
  storage.setItem('weknora_user', JSON.stringify({ id: 'user-test', tenant_id: '' }))
  const scope = createCareerScopeGuard(storage, () => {})
  assert.equal(scope.ensureCurrent(), true); scope.assertRequest(`Bearer ${tokenFor()}`, undefined)
  storage.setItem('weknora_user', JSON.stringify({ id: 'user-test', tenant_id: 'malformed' }))
  assert.equal(createCareerScopeGuard(storage, () => {}).ensureCurrent(), false)
})

test('transport transform rejects changed final headers while preserving native JSON encoding', async t => {
  const f = scopedFixture(t); const scope = createCareerScopeGuard(f.storage, () => {}); let config: any
  const api = f.evaluate(readFileSync(new URL('../../api/career.ts', import.meta.url), 'utf8'), { axios, '@/utils/request': { put: async (_url: string, _body: unknown, value: unknown) => { config = value; return success(savedProfile) } } })
  await api.saveCareerProfile(scope, emptyProfile())
  const headers = new axios.AxiosHeaders({ Authorization: `Bearer ${tokenFor()}` }); let data: unknown = emptyProfile()
  for (const transform of config.transformRequest) data = transform.call({}, data, headers)
  assert.equal(typeof data, 'string'); assert.equal(JSON.parse(data as string).expected_revision, 0)
  headers.set('Authorization', `Bearer ${tokenFor('other-user')}`)
  assert.throws(() => config.transformRequest[0](emptyProfile(), headers), CareerScopeChangedError)
})

function nativeRequestFixture(t: Parameters<typeof fixture>[0], refresh: () => Promise<string>) {
  const f = scopedFixture(t); const handlers: Record<string, any> = {}; let replays = 0
  const instance = Object.assign(async (_request: unknown) => { replays++; return success(null) }, {
    interceptors: { request: { use: (handler: unknown) => { handlers.request = handler } }, response: { use: (ok: unknown, error: unknown) => { handlers.success = ok; handlers.error = error } } },
  })
  f.evaluate(readFileSync(new URL('../../utils/request.ts', import.meta.url), 'utf8'), {
    axios: { create: () => instance },
    './index': { generateRandomString: () => 'test-request', MAX_FILE_SIZE_MB: 1, MAX_SKILL_BUNDLE_SIZE_MB: 1 },
    '@/i18n': { global: { t: (key: string) => key, locale: { value: 'zh-CN' } } },
    './api-base': { getApiBaseUrl: () => '' }, './uploadLimit': { isSkillBundleUploadUrl: () => false }, './requestTimeouts': { isTimeoutError: () => false, uploadTimeoutMs: () => 1000 },
    './authRefresh': { forceReloginRedirect: () => {}, isEmbedPage: () => false, refreshAccessTokenShared: refresh },
  })
  return { ...f, handlers, replays: () => replays }
}

test('native request guard blocks dispatch and response/error consumption after drift', async t => {
  let refreshes = 0
  const f = nativeRequestFixture(t, async () => { refreshes++; return tokenFor() }); const scope = createCareerScopeGuard(f.storage, () => {})
  const config = { url: '/api/v1/career/profile', headers: {}, assertCurrentContext: scope.assertCurrent }
  f.storage.setItem('weknora_selected_tenant_id', '2')
  assert.throws(() => f.handlers.request(config), CareerScopeChangedError)
  assert.throws(() => f.handlers.success({ config, status: 200, data: success(savedProfile) }), CareerScopeChangedError)
  await assert.rejects(f.handlers.error({ config, response: { status: 401 } }), CareerScopeChangedError)
  assert.equal(refreshes, 0); assert.equal(f.replays(), 0)
})

test('native 401 refresh cannot replay an old draft under a different account', async t => {
  const pending = deferred<string>(); const f = nativeRequestFixture(t, () => pending.promise); const scope = createCareerScopeGuard(f.storage, () => {})
  const config = { url: '/api/v1/career/profile', headers: {}, assertCurrentContext: scope.assertCurrent }
  const response = f.handlers.error({ config, response: { status: 401 } })
  f.storage.setItem('weknora_token', tokenFor('other-user')); pending.resolve(tokenFor('other-user'))
  await assert.rejects(response, CareerScopeChangedError); assert.equal(f.replays(), 0)
})

test('native 401 refresh still replays once under the same account and workspace', async t => {
  const pending = deferred<string>(); const f = nativeRequestFixture(t, () => pending.promise); const scope = createCareerScopeGuard(f.storage, () => {})
  const config = { url: '/api/v1/career/profile', headers: {}, assertCurrentContext: scope.assertCurrent }
  const response = f.handlers.error({ config, response: { status: 401 } })
  const rotated = tokenFor('user-test', 1, 2); f.storage.setItem('weknora_token', rotated); pending.resolve(rotated)
  await response; assert.equal(f.replays(), 1)
})

test('final header check rejects tenant drift even when current storage has not changed', async t => {
  const { storage } = scopedFixture(t); const scope = createCareerScopeGuard(storage, () => {})
  assert.throws(() => scope.assertRequest(`Bearer ${tokenFor()}`, '2'), CareerScopeChangedError)
})

test('native 401 refresh cannot replay a write into another selected workspace', async t => {
  const pending = deferred<string>(); const f = nativeRequestFixture(t, () => pending.promise); const scope = createCareerScopeGuard(f.storage, () => {})
  const config = { url: '/api/v1/career/goals', headers: {}, assertCurrentContext: scope.assertCurrent }
  const response = f.handlers.error({ config, response: { status: 401 } })
  f.storage.setItem('weknora_selected_tenant_id', '2'); pending.resolve(tokenFor())
  await assert.rejects(response, CareerScopeChangedError); assert.equal(f.replays(), 0)
})

test('dashboard hides all counts when a cross-tab account or tenant changes', async t => {
  const f = scopedFixture(t)
  const { vm } = f.component(new URL('./CareerDashboard.vue', import.meta.url), { './useCareerScope': f.scopeComposable, '@/api/career': { getCareerDashboard: async () => success({ profile_exists: true, goal_count: 2, active_goal_count: 1, resume_count: null, application_count: null, completed_interview_count: null, learning_checkin_count: null }) } })
  await flush(); assert.equal(vm.metrics[0].value, '2')
  f.storage.setItem('weknora_selected_tenant_id', '2'); f.window.dispatchEvent(new Event('focus'))
  assert.equal(vm.scopeChanged, true); assert.equal(vm.data, null); assert.equal(vm.metrics.length, 0)
})
