/** An access-loss lock is not released by an old read or by capability UI changes. */
export interface InterviewAccessState { lost: boolean; checking: boolean; error: string }
export function createInterviewAccessGate(state: InterviewAccessState, check: (signal: AbortSignal) => Promise<void>, assertCurrent: () => void, clearSources: () => void) {
 let version = 0, abort: AbortController | undefined, disposed = false
 function lose() { version++; abort?.abort(); state.lost = true; state.checking = false; state.error = ''; clearSources() }
 async function recover() {
  if (disposed || !state.lost || state.checking) return
  assertCurrent(); const token = ++version; abort = new AbortController(); state.checking = true; state.error = ''
  try { await check(abort.signal); assertCurrent(); if (!disposed && token === version) state.lost = false }
  catch { if (!disposed && token === version) state.error = '仍无法核对当前账号 / 空间访问权限；保留本地草稿与原请求标识，不产生新发送。' }
  finally { if (!disposed && token === version) state.checking = false }
 }
 return { lose, recover, dispose() { disposed = true; version++; abort?.abort(); state.checking = false; clearSources() } }
}
