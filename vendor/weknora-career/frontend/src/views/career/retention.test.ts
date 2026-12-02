import assert from 'node:assert/strict'
import { test } from 'node:test'
import { reactive } from 'vue'
import type { CareerResult } from '../../types/career'
import type { careerRetentionClient } from '../../api/careerRetention'
import type { RetentionPage, RetentionPreview, RetentionConfirmation, RetentionConfirm } from '../../types/careerRetention'
import { retentionController, retentionState, validRetentionPreview } from './retention'

const id = '00000000-0000-4000-8000-000000000001', key = '00000000-0000-4000-8000-000000000002'
const counts = { published_sessions: 0, messages: 0, outputs: 0, memories: 0, roadmaps: 0, pending_intents: 0, pending_runs: 0, unknown_runs: 0, disclosure_snapshots: 0 }
type Result<T> = CareerResult<T> & { readonly $httpStatus: number }
const ok = <T>(data: T): Result<T> => ({ success: true, data, $httpStatus: 200 })
function page(revision = 1, enabled = false): RetentionPage {
  return { scope: 'sources/v1', policy: { revision, enabled, resume_days: 30, job_days: 0, created_at: '2026-11-14T00:00:00Z', updated_at: '2026-11-14T00:00:00Z' }, maintenance_available: true, progress: { deleted_sources: 0, last_run_at: null, last_safe_code: '', pending_native_cleanup: 0, pending_projection_cleanup: 0, recent: [] } }
}
function preview(): RetentionPreview {
  return { id, scope: 'sources/v1', expected_revision: 1, resume_days: 30, job_days: 0, digest: 'a'.repeat(64), created_at: '2026-11-14T00:00:00Z', expires_at: '2026-11-14T00:05:00Z', assets: [{ target: { kind: 'resume', id, expected_revision: 1, operation: 'delete' }, title: 'SYNTHETIC private-fixture-title', last_updated_at: '2026-10-15T00:00:00Z', due_at: '2026-11-14T00:00:00Z', impact_counts: counts, delivery_may_have_occurred: false, items: [{ kind: 'resume', id, revision: 1, action: 'delete', created_at: '2026-10-15T00:00:00Z', delivery_may_have_occurred: false }] }] }
}
function deferred<T>() { let resolve: (value: T) => void = () => assert.fail('not initialized'); const promise = new Promise<T>(done => { resolve = done }); return { promise, resolve } }
function setup(state = retentionState()) {
  const sent: RetentionConfirm[] = []
  let server = page(), live = true
  const client: ReturnType<typeof careerRetentionClient> = {
    get: async () => ok(structuredClone(server)),
    disable: async body => { if (body.expected_revision !== server.policy.revision) throw { status: 409 }; server = page(server.policy.revision + 1, false); server.policy.resume_days = body.resume_days; server.policy.job_days = body.job_days; return ok(structuredClone(server)) },
    preview: async () => ok(preview()), getPreview: async () => ok(preview()),
    confirm: async (_id, body) => { sent.push(structuredClone(body)); server = page(2, true); return ok({ applied_revision: 2, page: structuredClone(server) }) },
  }
  const control = retentionController(state, client, () => live, () => key)
  return { state, client, control, sent, setServer(value: RetentionPage) { server = value }, setLive(value: boolean) { live = value } }
}

test('preview is non-destructive, needs explicit approval and unknown activation reuses only original request', async () => {
  const f = setup(); await f.control.load(); await f.control.preview(); await f.control.confirm(); assert.equal(f.sent.length, 0)
  f.state.approved = true
  f.client.confirm = async (_id, body) => { f.sent.push(structuredClone(body)); throw new Error('network after commit') }
  await f.control.confirm(); assert.equal(f.state.confirmUnknown, true); assert.equal(f.state.preview, null); assert.equal(JSON.stringify(f.state).includes('private-fixture-title'), false)
  f.client.confirm = async (_id, body) => { f.sent.push(structuredClone(body)); return ok({ applied_revision: 2, page: page(3, false) }) }
  await f.control.confirm(true); assert.deepEqual(f.sent[0], f.sent[1]); assert.equal(f.sent[0]?.idempotency_key, key); assert.equal(f.state.page?.policy.enabled, false); assert.equal(f.state.confirmUnknown, false)
})

test('late enable response cannot overwrite an explicitly newer disabled policy', async () => {
  const f = setup(), response = deferred<Result<RetentionConfirmation>>(); await f.control.load(); await f.control.preview(); f.state.approved = true
  f.client.confirm = async () => { f.setServer(page(2, true)); return response.promise }
  const enabling = f.control.confirm(); await f.control.stopCurrent(); assert.equal(f.state.page?.policy.revision, 3); assert.equal(f.state.page?.policy.enabled, false)
  response.resolve(ok({ applied_revision: 2, page: page(2, true) })); await enabling
  assert.equal(f.state.page?.policy.revision, 3); assert.equal(f.state.page?.policy.enabled, false); assert.doesNotMatch(f.state.feedback, /当前策略已启用/)
})

test('late preview cannot restore discarded private titles after stop advances revision', async () => {
  const f = setup(), response = deferred<Result<RetentionPreview>>(); await f.control.load(); f.client.preview = async () => response.promise
  const reading = f.control.preview(); await f.control.stopCurrent(); response.resolve(ok(preview())); await reading
  assert.equal(f.state.preview, null); assert.equal(JSON.stringify(f.state).includes('private-fixture-title'), false); assert.equal(f.state.page?.policy.revision, 2)
})

test('reading an unchanged disabled revision cannot dismiss an unknown in-flight activation', async () => {
  const f = setup(); await f.control.load(); await f.control.preview(); f.state.approved = true; f.client.confirm = async () => { throw new Error('unknown') }; await f.control.confirm()
  await f.control.load(); f.control.finishRecovery(); assert.equal(f.state.confirmUnknown, true); assert.ok(f.state.pendingConfirmation)
  await f.control.stopCurrent(); f.control.finishRecovery(); assert.equal(f.state.confirmUnknown, false); assert.equal(f.state.pendingConfirmation, null); assert.equal(f.state.page?.policy.enabled, false)
})

test('scope disposal discards a late preview without any confirmation', async () => {
  const f = setup(), response = deferred<Result<RetentionPreview>>(); await f.control.load(); f.client.preview = async () => response.promise
  const reading = f.control.preview(); f.setLive(false); f.control.dispose(); response.resolve(ok(preview())); await reading
  assert.equal(f.state.page, null); assert.equal(f.state.preview, null); assert.equal(f.sent.length, 0)
})

test('preview validation binds scope, settings, complete due set and exact UTC age', () => {
  const body = { expected_revision: 1, resume_days: 30, job_days: 0 }; assert.equal(validRetentionPreview(preview(), body), true)
  const wrongScope = { ...preview(), scope: 'all-assets' }; assert.equal(validRetentionPreview(wrongScope, body), false)
  assert.equal(validRetentionPreview(preview(), { ...body, resume_days: 1 }), false)
  const duplicate = preview(); const original = duplicate.assets[0]; assert.ok(original); duplicate.assets.push(structuredClone(original)); assert.equal(validRetentionPreview(duplicate, body), false)
  const age = preview(); const asset = age.assets[0]; assert.ok(asset); asset.due_at = '2026-11-13T00:00:00Z'; assert.equal(validRetentionPreview(age, body), false)
})

test('deployment disabled still permits explicit withdrawal but cannot initiate activation', async () => {
  const f = setup(), disabled = page(); disabled.maintenance_available = false; f.setServer(disabled); await f.control.load(); await f.control.preview(); f.state.approved = true; await f.control.confirm(); assert.equal(f.sent.length, 0)
  await f.control.stopCurrent(); assert.equal(f.state.page?.policy.enabled, false); assert.equal(f.state.page?.policy.revision, 2)
})

test('Vue reactive state publishes saved withdrawal and preserves an unknown response', async () => {
  const f = setup(reactive(retentionState())); await f.control.load()
  f.state.draft.resume_days = 10
  await f.control.disable()
  assert.equal(f.state.page?.policy.revision, 2)
  assert.equal(f.state.page?.policy.resume_days, 10)
  assert.equal(f.state.pendingDisabled, null)
  assert.match(f.state.feedback, /已保存期限并停用/)

  f.state.draft.resume_days = 12
  f.client.disable = async () => { throw new Error('response lost') }
  await f.control.disable()
  assert.equal(f.state.disableUnknown, true)
  assert.deepEqual(f.state.pendingDisabled, { expected_revision: 2, resume_days: 12, job_days: 0 })
  assert.equal(f.state.busy, false)
})

test('unconfirmed withdrawal payload keeps the original request available for recovery', async () => {
  const malformed = page(2); malformed.progress.deleted_sources = -1
  const wrongFields = page(2); wrongFields.policy.resume_days = 99
  for (const response of [malformed, page(2, true), page(3), wrongFields]) {
    const f = setup(reactive(retentionState())); await f.control.load()
    f.client.disable = async () => ok(response)
    await f.control.disable()
    assert.equal(f.state.disableUnknown, true)
    assert.deepEqual(f.state.pendingDisabled, { expected_revision: 1, resume_days: 30, job_days: 0 })
    assert.equal(f.state.page?.policy.revision, 1)
  }
})


test('failed stop read still invalidates an older in-flight private preview', async () => {
  const f = setup(), response = deferred<Result<RetentionPreview>>(); await f.control.load(); f.client.preview = async () => response.promise
  const reading = f.control.preview(); f.client.get = async () => { throw new Error('stop read unavailable') }; await f.control.stopCurrent()
  response.resolve(ok(preview())); await reading
  assert.equal(f.state.preview, null); assert.equal(JSON.stringify(f.state).includes('private-fixture-title'), false); assert.match(f.state.feedback, /停用结果尚未确认/)
})
