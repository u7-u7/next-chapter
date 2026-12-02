import type { CareerScopeGuard } from '../../views/career/scope'
import { opaqueRunID } from './generationRun'
export const approvedDocxMIME = 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'
export const approvedDocxMaxBytes = 4 * 1024 * 1024
export interface ApprovedExportSource {
 fetch(id: string, signal: AbortSignal): Promise<Blob>
 verifyVersion(id: string, signal: AbortSignal): Promise<void>
}
export interface ApprovedDocxDownloads { save(blob: Blob, name: string, assertCurrent: () => void): void; clear(): void }
export function initialApprovedExportState() { return { busy: false, message: '', error: '' } }
export function createApprovedExport(state: ReturnType<typeof initialApprovedExportState>, scope: CareerScopeGuard, source: ApprovedExportSource, downloads: ApprovedDocxDownloads, format: 'docx' | 'pdf' = 'docx', onUnavailable?: (status: number) => void) {
 const mime = format === 'pdf' ? 'application/pdf' : approvedDocxMIME
 let epoch = 0, request: AbortController | undefined
 function clear() { epoch++; request?.abort(); request = undefined; downloads.clear(); Object.assign(state, initialApprovedExportState()) }
 function current(n: number) { if (!scope.ensureCurrent()) { clear(); return false }; return n === epoch }
 async function download(id: string) {
  const n = epoch
  if (state.busy || !current(n)) return
  state.message = ''; state.error = ''
  if (!opaqueRunID(id)) { state.error = '批准版本编号无效，未发起下载。'; return }
  const controller = new AbortController(); request = controller; state.busy = true
  let verifying = false
  try {
   const blob = await source.fetch(id, controller.signal)
   if (!current(n)) return
   if (!(blob instanceof Blob) || blob.size === 0 || blob.size > approvedDocxMaxBytes || blob.type.split(';')[0]?.trim().toLowerCase() !== mime) throw Error('invalid export response')
   // A valid response can arrive after the source was revoked while its bytes were in transit.
   verifying = true
   await source.verifyVersion(id, controller.signal)
   if (!current(n)) return
   verifying = false
   scope.assertCurrent()
   downloads.save(blob, `career-approved-${id.toLowerCase()}.${format}`, scope.assertCurrent)
   if (current(n)) state.message = '已交给浏览器下载此批准版本；请自行确认文件是否保存成功。'
  } catch (cause) {
   if (!current(n)) return
   const status = (cause as { status?: number } | null)?.status
   state.error = status === 401 || status === 403 ? '当前身份或空间无权下载，请核对登录状态。' : status === 404 ? '此批准版本不存在或当前无法访问。' : status === 409 ? '版本状态已变化，无法导出；请刷新后重新核对。' : verifying ? '无法核对当前下载权限，请手动重试。' : status === 422 ? (format === 'pdf' ? 'PDF 无法处理此版本的字符、换行或容量，未启动下载；已批准内容未改动，可改用 DOCX。' : '服务端暂不支持此版本的内容格式，未启动下载；现有批准版本未被改动。') : '下载未完成或返回文件无效。可手动重试，不会重新生成或批准内容。'
   // 明确失去访问权后，页面也须丢弃此前读出的原文和批准快照。
   if (status === 401 || status === 403 || status === 404) { downloads.clear(); onUnavailable?.(status) }
  } finally { if (current(n)) { state.busy = false; request = undefined } }
 }
 return { download, clear }
}
