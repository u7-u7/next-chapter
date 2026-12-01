export class AppError extends Error {
  constructor(readonly status: number, readonly code: string, message: string) { super(message) }
}
export const notFound = () => new AppError(404, 'not_found', '记录不存在或已不可访问。')
export const conflict = () => new AppError(409, 'revision_conflict', '配置已在别处更新，请刷新后核对。')
