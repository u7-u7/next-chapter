import {jsonSnapshot} from '../../views/career/state'
import type { CareerGenerationIntent, CareerGenerationRun } from '../../types/careerGeneration'
import type { CareerScopeGuard } from '../../views/career/scope'

export interface GenerationDisclosureClient {
  issue(compositionId: string, revision: number, modelId: string, parentRunId?: string): Promise<CareerGenerationIntent>
  get(intentId: string): Promise<CareerGenerationIntent>
  confirm(intentId: string, key: string): Promise<CareerGenerationRun>
}
export interface LegacyGenerationRecovery {intent_id:string;key:string;composition_id:string;boundary_revision:number;model_id:string}
export interface GenerationDisclosureState {
  opaque:LegacyGenerationRecovery|null
  phase: 'empty' | 'loading' | 'ready' | 'sending' | 'submitted' | 'uncertain' | 'expired' | 'invalidated' | 'error'
  intent: CareerGenerationIntent | null
  approved: boolean
  run: CareerGenerationRun | null
  message: string
}
export function initialDisclosureState(): GenerationDisclosureState {
  return { opaque:null, phase: 'empty', intent: null, approved: false, run: null, message: '' }
}
// State is supplied by Vue reactive() (or an isolated test). Never persists private
// payloads or consent in browser storage. Every response is fenced by scope+epoch.
export function createGenerationDisclosure(state: GenerationDisclosureState, client: GenerationDisclosureClient, scope: CareerScopeGuard, now: () => number = Date.now, makeKey: () => string = () => crypto.randomUUID()) {
  let epoch = 0
  let requestKey = ''
  let target: { composition: string; revision: number; model: string; parent: string | null } | null = null
  function clear(phase: GenerationDisclosureState['phase'], message = '', preserve = false) {
    const opaque=preserve&&state.intent&&requestKey&&target&&['sending','uncertain'].includes(state.phase)?{intent_id:state.intent.id,key:requestKey,composition_id:target.composition,boundary_revision:target.revision,model_id:target.model}:preserve?state.opaque:null
    state.opaque=opaque
    epoch++; requestKey = ''; target = null
    state.intent = null; state.approved = false; state.run = null; state.phase = phase; state.message = message
  }
  function invalidate() { clear('invalidated', '账号、工作空间或资料版本已改变，请重新载入后核对。',true) }
  function current(n: number) {
    if (!scope.ensureCurrent()) { invalidate(); return false }
    return epoch === n
  }
  function validIntent(intent: CareerGenerationIntent) {
    return target && intent.id && intent.composition_id === target.composition && intent.boundary_revision === target.revision && intent.model_id === target.model && intent.parent_run_id === target.parent &&
      !!intent.provider && !!intent.model_name && !!intent.destination && typeof intent.exact_payload === 'object' && intent.exact_payload !== null &&
      Array.isArray(intent.exact_payload.groups) && Array.isArray(intent.exact_payload.requirements) &&
      Number.isFinite(Date.parse(intent.expires_at)) && Date.parse(intent.expires_at) > now()
  }
  function tick() {
    if (!scope.ensureCurrent()) { invalidate(); return }
    if (state.intent && Date.parse(state.intent.expires_at) <= now() && state.phase !== 'sending' && state.phase !== 'submitted' && state.phase !== 'uncertain') {
      clear('expired', '本次发送意向已过期，未发送资料。请重新核对新的意向。')
    }
  }
  async function load(composition: string, revision: number, model: string, parent?: string) {
    // Never create a new intent implicitly after a potentially delivered confirm.
    if (state.opaque || state.phase === 'sending' || state.phase === 'uncertain' || state.phase === 'submitted' || state.phase === 'loading') return
    clear('loading')
    target = { composition, revision, model, parent: parent || null }
    const n = epoch
    if (!current(n)) return
    try {
      const intent = await client.issue(composition, revision, model, parent)
      if (!current(n)) return
      if (!validIntent(intent) || intent.consumed) { clear('error', '服务端发送意向无效或已使用，请重新核对。'); return }
      state.intent = jsonSnapshot(intent); state.phase = 'ready'; state.approved = false
      requestKey = makeKey()
    } catch { if (current(n)) { state.phase = 'error'; state.message = '无法获取发送预览，未发送资料。'; state.intent = null } }
  }
  function approve(value: boolean) { tick(); state.approved = state.phase === 'ready' && !!state.intent && value }
  async function submit(recovery = false) {
    tick()
    if ((!recovery && (state.phase !== 'ready' || !state.approved)) || (recovery && state.phase !== 'uncertain') || !state.intent || !requestKey) return
    const n = epoch, id = state.intent.id, key = requestKey
    if (!current(n)) return
    state.phase = 'sending'; state.approved = false; state.message = ''
    try {
      const run = await client.confirm(id, key)
      if (!current(n)) return
      if (!target || run.composition_id !== target.composition || run.boundary_revision !== target.revision || run.model_id !== target.model || !run.id) {
        state.phase = 'uncertain'; state.message = '提交结果与预览不一致，请核对本次提交；不会自动再次发送。'; return
      }
      state.run = jsonSnapshot(run); state.intent = null; requestKey = ''; state.phase = 'submitted'
    } catch {
      if (current(n)) { state.phase = 'uncertain'; state.message = '未能确认提交结果，可能已进入处理。不会自动重试或创建新意向。' }
    }
  }
  function dismiss() {
    if (state.phase === 'sending' || state.phase === 'uncertain' || state.phase === 'submitted') return
    clear('empty')
  }
  // Rechecking the *same* persisted consent/key is explicit; it never issues a new intent.
  const recover = () => submit(true)
  return { load, approve, submit: () => submit(false), recover, dismiss, invalidate, tick }
}
