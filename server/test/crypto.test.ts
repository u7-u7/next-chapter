import assert from 'node:assert/strict'
import test from 'node:test'
import { randomBytes } from 'node:crypto'
import { seal, unseal } from '../src/crypto.js'

test('personal keys are randomized and cannot move between users, providers or revisions', () => {
  const key = randomBytes(32)
  const a = seal(key, 'tenant-a:user-a', 'deepseek', 1, 'SYNTHETIC-USER-KEY')
  const b = seal(key, 'tenant-a:user-a', 'deepseek', 1, 'SYNTHETIC-USER-KEY')
  assert.notEqual(a, b)
  assert.ok(!a.includes('SYNTHETIC'))
  assert.equal(unseal(key, 'tenant-a:user-a', 'deepseek', 1, a), 'SYNTHETIC-USER-KEY')
  for (const [owner, provider, revision] of [['tenant-a:user-b', 'deepseek', 1], ['tenant-b:user-a', 'deepseek', 1], ['tenant-a:user-a', 'openai', 1], ['tenant-a:user-a', 'deepseek', 2]] as const) {
    assert.throws(() => unseal(key, owner, provider, revision, a))
  }
  assert.throws(() => unseal(randomBytes(32), 'tenant-a:user-a', 'deepseek', 1, a))
})
