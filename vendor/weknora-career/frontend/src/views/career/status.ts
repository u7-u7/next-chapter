import type { CareerCapabilities, CareerDashboard, CareerExtractionCapabilities } from '../../types/career'
import type { CareerGenerationCapabilities } from '../../types/careerGeneration'
import { careerPages } from './catalog'
const object = (value: unknown): value is Record<string, unknown> => !!value && typeof value === 'object' && !Array.isArray(value)
const text = (value: unknown): value is string => typeof value === 'string' && value.length <= 2000
const count = (value: unknown): value is number => Number.isSafeInteger(value) && (value as number) >= 0
export function validDashboard(value: unknown): value is CareerDashboard {
  return object(value) && typeof value.profile_exists === 'boolean' && count(value.goal_count) && count(value.active_goal_count) && value.active_goal_count <= value.goal_count && ['resume_count', 'application_count', 'completed_interview_count', 'learning_checkin_count'].every(key => value[key] === null || count(value[key]))
}
export function validCapabilities(value: unknown): value is CareerCapabilities {
  if (!object(value) || !text(value.api_version) || !text(value.stage) || typeof value.native_context !== 'boolean' || typeof value.openviking_context !== 'boolean' || !Array.isArray(value.modules) || value.modules.length > 15) return false
  const ids = new Set<string>()
  return value.modules.every(item => {
    if (!object(item) || !text(item.id) || !careerPages.some(page => page.id === item.id) || ids.has(item.id) || item.route !== `/career/${item.id}` || !['foundation', 'planned', 'available', 'unavailable'].includes(String(item.status)) || !text(item.reason)) return false
    ids.add(item.id); return true
  })
}
export function validExtraction(value: unknown): value is CareerExtractionCapabilities {
  return object(value) && typeof value.configured === 'boolean' && typeof value.ready === 'boolean' && !(value.ready && !value.configured) && text(value.parser_version) && ['timeout_seconds', 'max_attempts', 'max_active_runs'].every(key => count(value[key])) && (value.reason === null || text(value.reason))
}
export function validGeneration(value: unknown): value is CareerGenerationCapabilities {
  if (!object(value) || typeof value.available !== 'boolean' || !text(value.reason) || !Array.isArray(value.models) || value.models.length > 1000 || (value.available && !value.models.length)) return false
  const ids = new Set<string>()
  return value.models.every(model => {
    if (!object(model) || !['id', 'provider', 'model_name', 'destination'].every(key => text(model[key]) && (model[key] as string).trim()) || ids.has(model.id as string)) return false
    ids.add(model.id as string); return true
  })
}
/** Read errors never disclose server/provider bodies or imply a write occurred. */
export function statusReadError(value: unknown): string {
  const error = value as { status?: number; $httpStatus?: number; code?: number; error?: { code?: number } } | null
  const status = error?.status ?? error?.$httpStatus, code = error?.code ?? error?.error?.code
  if (status === 401 || code === 1001) return '登录状态已失效，请重新登录。'
  if (status === 403 || code === 1002) return '当前账号或工作空间无法读取此状态。'
  if (status === 404 || code === 1003) return '状态接口未部署或不可访问，请联系管理员。'
  return '暂时无法读取服务状态；未确认的数据不会显示为可用，请重试。'
}
export function capabilityReason(reason: string | null): string {
  const reasons: Record<string, string> = { ready: '当前账号可在对应流程中选择可用模型。', disabled: '部署端未启用', unavailable: '部署依赖不可用', no_available_models: '没有当前账号可用且被允许的模型', model_unavailable: '没有当前账号可用且被允许的模型', retrieval_unavailable: '私有检索尚未就绪', storage_unavailable: '私有记录存储尚未就绪', not_configured: '尚未配置', parser_unavailable: '解析服务未就绪', queue_unavailable: '任务队列未就绪', invalid_configuration: '解析部署配置无效，请管理员核对', dispatcher_unavailable: '面试任务派发器不可用', memory_context_unavailable: '已确认记忆上下文依赖不可用' }
  return reason ? reasons[reason] ?? '服务返回了未识别的状态原因，请联系管理员核对。' : '无额外原因；这不是实际运行成功的证明。'
}
