/** Latest-read guard: navigation/retry never lets an older response overwrite a newer one. */
export function latestRead() {
  let generation = 0
  let controller: AbortController | undefined
  return {
    start() {
      controller?.abort()
      controller = new AbortController()
      const current = ++generation
      return { signal: controller.signal, isCurrent: () => generation === current }
    },
    cancel() { generation++; controller?.abort() },
  }
}
export function mergeRevisionValue<T>(base: T, draft: T, latest: T, equal = (a: T, b: T) => JSON.stringify(a) === JSON.stringify(b)): { value: T } | null {
  if (equal(draft, base)) return { value: latest }
  if (equal(latest, base) || equal(draft, latest)) return { value: draft }
  return null
}

export function requireSuccess<T extends { success: boolean }>(result: T): T {
  if (!result.success) throw new Error('Career request did not succeed')
  return result
}
export function careerError(error: unknown, operation: 'write' | 'delete' = 'write'): string {
  const value = error as { status?: number; $httpStatus?: number; code?: number; error?: { code?: number } } | null
  const status = value?.status ?? value?.$httpStatus
  const code = value?.code ?? value?.error?.code
  if (status === 409 || code === 1005) return operation === 'delete'
    ? '数据已在其他页面更新。删除尚未完成，请关闭确认窗口、刷新目标列表后再核对。'
    : '数据已在其他页面更新。你的草稿仍保留，请先重新加载最新数据，再核对并保存。'
  if (status === 401 || code === 1001) return '登录状态已失效，请重新登录后再试。'
  if (status === 403 || code === 1002) return '当前账号或工作空间无法访问此功能。'
  if (status === 404 || code === 1003) return '记录不存在或已不可访问。请重新加载；若 Career 接口未部署，请联系管理员。'
  if (status === 400 || code === 1010) return '提交内容不符合要求，请检查字段后重试。'
  if (status === 408 || status === 504 || code === 1009) return '请求超时。写入结果可能尚未确认，请先刷新核对，避免重复提交。'
  return '暂时无法连接 Career 服务。数据未确认，请检查服务后重试；写入失败时请先刷新核对。'
}
export function displayCount(value: number | null): string { return value === null ? '待接入' : String(value) }

/** Deep snapshot of JSON API DTOs, including nested Vue proxies. This is not a
 * clone for Blob, DOM nodes, controllers or other non-JSON browser resources. */
export function jsonSnapshot<T>(value:T):T{return JSON.parse(JSON.stringify(value)) as T}
