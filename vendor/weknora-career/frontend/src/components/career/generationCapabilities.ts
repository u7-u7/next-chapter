import type { CareerGenerationCapabilities } from '../../types/careerGeneration'
/** Treat malformed, disabled, or duplicate-model capabilities as unavailable. */
export function usableGenerationCapabilities(value: unknown): value is CareerGenerationCapabilities {
  if (!value || typeof value !== 'object') return false
  const v = value as CareerGenerationCapabilities
  if (v.available !== true || !Array.isArray(v.models) || !v.models.length) return false
  const ids = new Set<string>()
  return v.models.every(m => {
    if (!m || ![m.id, m.provider, m.model_name, m.destination].every(x => typeof x === 'string' && x.trim()) || ids.has(m.id)) return false
    ids.add(m.id); return true
  })
}
