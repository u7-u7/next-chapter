import type { CareerDocumentKind } from '../../types/career'

export const careerFileLimit = 10 * 1024 * 1024
export function emptyDocumentDraft() { return { title: '', company: '', location: '', text: '' } }
export type CareerDocumentDraft = ReturnType<typeof emptyDocumentDraft>
const length = (value: string) => Array.from(value).length
export function validateDocumentDraft(kind: CareerDocumentKind, draft: CareerDocumentDraft, file: Pick<File, 'name' | 'size'> | null): string | null {
  if (!draft.title.trim()) return '请填写名称。'
  if (length(draft.title.trim()) > 120) return '名称最多 120 个字符。'
  if (/[\x00-\x08\x0b\x0c\x0e-\x1f]/.test(draft.title + draft.company + draft.location + draft.text)) return '内容含有不支持的控制字符。'
  if (kind === 'job') {
    if (length(draft.company.trim()) > 120 || length(draft.location.trim()) > 120) return '公司和地点各最多 120 个字符。'
    if (!draft.text.trim()) return '请粘贴真实岗位描述原文。'
    if (length(draft.text.trim()) > 20000) return '岗位原文最多 20000 个字符。'
  } else {
    if (!file) return '请选择 PDF 或 DOCX 原文件。'
    if (!/\.(pdf|docx)$/i.test(file.name)) return '仅支持 PDF 和 DOCX 文件；文件内容还将由服务端验证。'
    if (file.size < 1 || file.size > careerFileLimit) return '文件不能为空，且最大为 10 MiB。'
    if (/[\/\\\x00-\x1f]/.test(file.name) || file.name === '.' || file.name === '..') return '文件名无效，请重命名后再上传。'
  }
  return null
}

/** Keep one key for an uncertain retry of unchanged input; changed input gets a fresh key. Never persisted. */
export function documentIntent(newKey: () => string = () => crypto.randomUUID()) {
  let fingerprint: string | undefined
  let key = ''
  return {
    forInput(input: string) { if (input !== fingerprint) { fingerprint = input; key = newKey() }; return key },
    reset() { fingerprint = undefined; key = '' },
  }
}
export function documentError(error: unknown, operation: 'save' | 'delete' | 'read' | 'download' = 'save'): string {
  const value = error as { status?: number; $httpStatus?: number; error?: { code?: number; details?: { reason?: string } } } | null
  const status = value?.status ?? value?.$httpStatus
  if (value?.error?.details?.reason === 'source_capacity_exceeded') return '已达到私有来源容量限制：每个账号在当前空间最多 100 份记录、每份 50 个版本、原件合计 200 MiB。请先清理不再需要的记录。'
  if (status === 409 || value?.error?.code === 1005) return operation === 'delete'
    ? '版本已变化，删除尚未完成。请关闭确认窗口，刷新列表后重新核对。'
    : '记录版本或重试内容发生冲突。草稿仍保留；请刷新核对，取消草稿并重新打开后再保存。'
  if (status === 413) return '文件超过上传限制。PDF / DOCX 最大为 10 MiB，请同时核对服务器上传限制。'
  if (status === 400 || status === 415 || value?.error?.code === 1010) return '内容或文件未通过初检。请核对字段、文件格式和大小；格式初检不代表可完整解析或已通过恶意文件检测。'
  if (status === 404 || value?.error?.code === 1003) return '记录不存在或已不可访问。请刷新列表核对，旧的重试不会重新创建已删除的记录。'
  if (status === 401 || value?.error?.code === 1001) return '登录已失效，请重新登录后重试。'
  if (status === 403 || value?.error?.code === 1002) return '当前账号或工作空间无法访问此私有记录。'
  if (operation === 'save') return '尚未确认保存结果。草稿已保留；请先刷新核对，或对未修改的草稿安全重试（沿用同一请求标识）。'
  if (operation === 'delete') return '尚未确认删除结果。请刷新核对；暂不显示删除成功。'
  return operation === 'download' ? '下载未完成，请核对连接后重试。' : '读取失败，请检查 Career 服务后重试；这不是空列表。'
}
export function fileSize(bytes: number) { return bytes >= 1024 * 1024 ? `${(bytes / 1024 / 1024).toFixed(1)} MiB` : `${Math.ceil(bytes / 1024)} KiB` }
export function documentTime(value: string) { const date = new Date(value); return Number.isNaN(date.getTime()) ? '时间未知' : date.toLocaleString('zh-CN', { hour12: false }) }

/** Short-lived local URLs are revoked on completion, scope change and unmount. No public URL is produced. */
export function documentDownloads() {
  const active = new Map<string, ReturnType<typeof setTimeout>>()
  function clear() { for (const [url, timer] of active) { clearTimeout(timer); URL.revokeObjectURL(url) }; active.clear() }
  function save(blob: Blob, fileName: string, assertCurrent: () => void) {
    assertCurrent()
    const url = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    try {
      assertCurrent()
      anchor.href = url
      anchor.download = fileName.replace(/[\/\\\x00-\x1f]/g, '_') || 'resume'
      anchor.rel = 'noopener'
      anchor.hidden = true
      document.body.appendChild(anchor)
      anchor.click()
      active.set(url, setTimeout(() => { URL.revokeObjectURL(url); active.delete(url) }, 1000))
    } catch (error) { URL.revokeObjectURL(url); throw error }
    finally { anchor.remove() }
  }
  return { save, clear }
}

export function resumeUploadBody(title: string, file: File, idempotencyKey: string, revision?: number) {
  const body = new FormData()
  body.append('title', title.trim())
  body.append('file', file)
  body.append('idempotency_key', idempotencyKey)
  if (revision !== undefined) body.append('expected_revision', String(revision))
  return body
}

export type FileUploadFields = {kind:CareerDocumentKind;documentId?:string;expectedRevision?:number;title:string;company:string;location:string}
export type FrozenFileUpload = Readonly<FileUploadFields & {file:File;key:string}>
/** File is immutable browser data. Never recompute a key from edited fields after dispatch. */
export function fileUploadIntent(newKey:()=>string=()=>crypto.randomUUID()) {
 let frozen:FrozenFileUpload|null=null
 let opaque:{key:string;documentId:string;kind:CareerDocumentKind}|null=null
 return {
  prepare(fields:FileUploadFields,file:File):FrozenFileUpload {if(opaque)throw new Error('Reconcile previous upload first');if(!frozen)frozen=Object.freeze({...fields,file,key:newKey()});return frozen},
  current:()=>frozen,
  privateGone(){if(frozen)opaque={key:frozen.key,documentId:frozen.documentId??'',kind:frozen.kind};frozen=null;return opaque},
  opaque:()=>opaque,
  settle(){frozen=null},
  acknowledge(){opaque=null},
  clear(){frozen=null;opaque=null},
 }
}
export function fileUploadBody(value:FrozenFileUpload) {const body=resumeUploadBody(value.title,value.file,value.key,value.expectedRevision);if(value.kind==='job'){body.append('company',value.company);body.append('location',value.location)}return body}
export function knownDocumentFailure(error:unknown) {const e=error as {status?:number;$httpStatus?:number;response?:{status?:number}};return [400,401,403,404,409,413,415,422].includes(e?.response?.status??e?.status??e?.$httpStatus??0)}
