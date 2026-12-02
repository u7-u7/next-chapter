import type { InterviewView, InterviewSession, InterviewMessage, InterviewCreate, InterviewAnswer, InterviewMode, InterviewStatus } from '../../types/careerInterview'
import { careerError, requireSuccess } from './state'
import { responseStatus } from './applications'
export interface InterviewClient {
 list(mode: InterviewMode | '', status: InterviewStatus | '', offset: number, signal?: AbortSignal): Promise<{success: boolean; data: InterviewSession[]; total: number}>
 get(id: string, signal?: AbortSignal): Promise<{success: boolean; data: InterviewView}>
 create(body: InterviewCreate, key: string): Promise<{success: boolean; data: InterviewView}>
 answer(id: string, body: InterviewAnswer): Promise<{success: boolean; data: { session: InterviewSession; message: InterviewMessage }}>
 end(id: string, revision: number): Promise<{success: boolean; data: InterviewSession}>
 cancel(id: string, revision: number): Promise<{success: boolean; data: InterviewSession}>
 remove(id: string, revision: number): Promise<{success: boolean; data: null}>
}
export interface InterviewState {
 rows: InterviewSession[]; total: number; offset: number; mode: InterviewMode | ''; status: InterviewStatus | ''
 current: InterviewView | null; answerText: string; answerLocked: boolean; answerConflict: boolean; busy: boolean; reading: boolean; listing: boolean; error: string; notice: string
 pendingCreate: { body: InterviewCreate; key: string } | null
 pendingAnswer: { sessionId: string; body: InterviewAnswer } | null
}
export function interviewState(): InterviewState { return { rows: [], total: 0, offset: 0, mode: '', status: '', current: null, answerText: '', answerLocked: false, answerConflict: false, busy: false, reading: false, listing: false, error: '', notice: '', pendingCreate: null, pendingAnswer: null } }
/** Never invent a question. Only the exact final server-owned question is answerable. */
export function pendingInterviewQuestion(view: InterviewView | null): InterviewMessage | null {
 if (!view || view.session.status !== 'active' || !validInterviewTranscript(view.messages)) return null
 const last = view.messages.at(-1)
 return last?.role === 'assistant' && last.kind === 'question' && last.sequence % 2 === 1 ? last : null
}
export function canEndInterview(view: InterviewView | null): boolean {
 if (!view || view.session.status !== 'active' || view.messages.length < 2 || view.messages.length % 2 !== 0) return false
 return validInterviewTranscript(view.messages)
}
export function validInterviewTranscript(messages: InterviewMessage[]): boolean { return messages.every((m, i) => m.sequence === i + 1 && (i % 2 === 0 ? m.role === 'assistant' && m.kind === 'question' : m.role === 'user' && (m.kind === 'answer' || (m.kind === 'skipped' && m.text === '')))) }
export function sameInterviewQuestion(view: InterviewView | null, pending: InterviewAnswer): boolean { const question = pendingInterviewQuestion(view); return !!question && question.id === pending.question_id && question.sequence === pending.question_sequence }
export function interviewMessageLabel(message: InterviewMessage) { return message.role === 'assistant' && message.kind === 'question' ? '面试问题（服务器记录）' : message.role === 'user' && message.kind === 'answer' ? '你的回答' : message.role === 'user' && message.kind === 'skipped' ? '你明确跳过的问题' : '未知消息类型（仅原文展示）' }
export function interviewAnswerLength(text: string): number { return Array.from(text).length }
export function validInterviewAnswer(text: string): boolean { return !!text.trim() && interviewAnswerLength(text) <= 8000 }
export function createInterviewController(state: InterviewState, client: InterviewClient, assertCurrent: () => void, newKey: () => string = () => crypto.randomUUID()) {
 let epoch = 0, readVersion = 0, listVersion = 0, disposed = false
 let readAbort: AbortController | undefined, listAbort: AbortController | undefined
 const active = (token: number) => !disposed && token === epoch
 function clear() { epoch++; readVersion++; listVersion++; readAbort?.abort(); listAbort?.abort(); Object.assign(state, interviewState()) }
 async function list() {
  if (disposed) return
  assertCurrent(); const token = epoch, version = ++listVersion; listAbort?.abort(); listAbort = new AbortController(); state.listing = true
  try { const result = requireSuccess(await client.list(state.mode, state.status, state.offset, listAbort.signal)); assertCurrent(); if (active(token) && version === listVersion) { state.rows = result.data; state.total = result.total } }
  catch (e) { if (active(token) && version === listVersion) { state.error = careerError(e); state.rows = [] } }
  finally { if (active(token) && version === listVersion) state.listing = false }
 }
 async function select(id: string, discard: () => boolean) {
  if (disposed || state.busy || ((state.answerText || state.pendingAnswer || state.pendingCreate) && !discard())) return false
  assertCurrent(); const token = epoch, version = ++readVersion; readAbort?.abort(); readAbort = new AbortController()
  state.current = null; state.answerText = ''; state.answerLocked = false; state.answerConflict = false; state.pendingAnswer = null; state.pendingCreate = null; state.error = ''; state.notice = ''; state.reading = true
  try { const result = requireSuccess(await client.get(id, readAbort.signal)); assertCurrent(); if (active(token) && version === readVersion) { if (result.data.session.id !== id) throw Error('wrong session'); state.current = result.data } }
  catch (e) { if (active(token) && version === readVersion) state.error = careerError(e) }
  finally { if (active(token) && version === readVersion) state.reading = false }
  return true
 }
 async function create(body: InterviewCreate) {
  if (disposed || state.busy) return
  assertCurrent(); readVersion++; readAbort?.abort(); state.reading = false; const token = epoch; state.busy = true; state.error = ''; state.notice = ''
  if (!state.pendingCreate) state.pendingCreate = { body: structuredClone(body), key: newKey() }
  try { const result = requireSuccess(await client.create(state.pendingCreate.body, state.pendingCreate.key)); assertCurrent(); if (!active(token)) return
   state.current = result.data; state.pendingCreate = null; state.answerText = ''; state.answerLocked = false; state.notice = result.data.session.status === 'draft' && result.data.messages.length === 0 ? '已保存空会话草稿；未生成问题，也未发送到模型。' : '已核对先前创建的会话，展示服务器当前记录；创建请求未调用模型。'; await list()
  } catch (e) { if (active(token)) state.error = `${careerError(e)} 创建恢复将使用原内容和同一个幂等键，不会自动新建。` }
  finally { if (active(token)) state.busy = false }
 }
 async function answer(skipped: boolean) {
  if (disposed || state.busy || (state.answerLocked && !state.pendingAnswer) || !state.current) return
  assertCurrent(); const token = epoch; const question = pendingInterviewQuestion(state.current)
  if (!state.pendingAnswer) {
   if (!question) return
   if (!skipped && !validInterviewAnswer(state.answerText)) { state.error = '回答须为非空白正文，最多 8000 个 Unicode 字符；内容未截断。'; return }
   state.pendingAnswer = { sessionId: state.current.session.id, body: { expected_revision: state.current.session.revision, question_id: question.id, question_sequence: question.sequence, text: skipped ? '' : state.answerText, skipped, idempotency_key: newKey() } }
  }
  state.busy = true; state.error = ''; state.notice = ''; state.answerConflict = false
  try {
   const result = requireSuccess(await client.answer(state.pendingAnswer.sessionId, state.pendingAnswer.body)); assertCurrent(); if (!active(token)) return
   if (result.data.session.id !== state.pendingAnswer.sessionId) throw Error('wrong answer session')
   state.pendingAnswer = null; state.answerText = ''; state.answerLocked = false; state.answerConflict = false; state.current = { session: result.data.session, messages: [...state.current.messages.filter(message => message.id !== result.data.message.id), result.data.message].sort((a, b) => a.sequence - b.sequence) }; state.notice = '回答已保存；正在读取最新会话。'
   const updated = requireSuccess(await client.get(result.data.session.id)); assertCurrent(); if (active(token)) { if (updated.data.session.id !== result.data.session.id) throw Error('wrong session'); state.current = updated.data; state.notice = '回答已保存；生成下一题、追问或复盘需要另行预览与同意，不会自动发送。' }
  } catch (e) { if (active(token)) { state.error = careerError(e); state.answerConflict = responseStatus(e) === 409 } }
  finally { if (active(token)) state.busy = false }
 }
 async function recheckAnswer(confirmSameQuestion: () => boolean) {
  if (disposed || state.busy || !state.current || !state.pendingAnswer) return
  assertCurrent(); const token = epoch; state.busy = true
  try { const view = requireSuccess(await client.get(state.pendingAnswer.sessionId)).data; assertCurrent(); if (!active(token)) return
   if (view.session.id !== state.pendingAnswer.sessionId) throw Error('wrong session')
   state.current = view
   if (!sameInterviewQuestion(view, state.pendingAnswer.body)) { state.answerLocked = true; state.notice = '服务器当前问题已变化或会话已终止。旧回答草稿已锁定供复制，不会提交到新问题。'; return }
   if (!state.answerConflict) { state.notice = '上一请求结果仍未确认。已读取同一问题，但仍保留原正文、修订和幂等键；只能显式重试原请求。'; return }
   if (confirmSameQuestion()) { state.pendingAnswer = { sessionId: view.session.id, body: { ...state.pendingAnswer.body, expected_revision: view.session.revision, idempotency_key: newKey() } }; state.notice = '已明确复核同一个问题与序号；下一次提交使用核对后的修订。'; state.answerLocked = false; state.answerConflict = false }
  } catch (e) { if (active(token)) { state.error = careerError(e); if ([403, 404].includes(responseStatus(e) ?? 0)) { state.current = null; state.rows = []; state.total = 0; state.answerLocked = true; state.notice = '会话不可访问，已清除持久问答。仅保留你本地尚未确认的回答草稿供复制。' } } }
  finally { if (active(token)) state.busy = false }
 }
 async function action(kind: 'end' | 'cancel' | 'remove', confirm: () => boolean) {
  if (disposed || state.busy || !state.current || state.pendingAnswer || state.pendingCreate || !confirm()) return
  if (kind === 'end' && !canEndInterview(state.current)) return
  assertCurrent(); const token = epoch; state.busy = true; state.error = ''
  try { const response = requireSuccess(await client[kind](state.current.session.id, state.current.session.revision)); assertCurrent(); if (!active(token)) return
   if (kind === 'remove') state.current = null
   else if (response.data) { if (response.data.id !== state.current.session.id) throw Error('wrong session'); state.current = { ...state.current, session: response.data } }
   state.answerText = ''; state.answerLocked = false; state.notice = kind === 'cancel' ? '会话已取消；不保证撤回任何已发送的远端调用。' : kind === 'end' ? '会话已结束；没有生成评分或复盘。' : '会话已删除，未删除简历/JD 来源。'; await list()
  } catch (e) { if (active(token)) state.error = careerError(e, kind === 'remove' ? 'delete' : 'write') }
  finally { if (active(token)) state.busy = false }
 }
 return { list, select, create, answer, recheckAnswer, action, clear, invalidatePrivate() {
  const draft = state.answerText, pending = state.pendingAnswer, creating = state.pendingCreate
  clear(); state.answerText = draft; state.pendingAnswer = pending; state.pendingCreate = creating; state.answerLocked = !!draft || !!pending
  state.notice = '会话访问已失效，持久问答与历史已清除；仅保留本地未确认输入和原请求标识供核对。'
 }, dispose() { clear(); disposed = true } }
}
