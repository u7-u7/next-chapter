/** Private generation disclosure. These are public views, never credentials or owner/config hashes. */
export interface CareerGenerationPayload {
  groups: { id: string; kind: string; members: { id: string; field: string; value: string; origin: string }[] }[]
  requirements: { id: string; value: string; origin: string }[]
}
export interface CareerGenerationIntent {
  id: string
  composition_id: string
  boundary_revision: number
  model_id: string
  provider: string
  model_name: string
  destination: string
  exact_payload: CareerGenerationPayload
  created_at: string
  expires_at: string
  consumed: boolean
  parent_run_id: string | null
  prior_delivery_may_have_occurred: boolean
}
export interface CareerGenerationRun {
  operation?:'rewrite'|''
  rewrite_target_ids?:string[]
  base_approved_id?:string|null
  include_rewrite_reason?:boolean
  id: string
  composition_id: string
  boundary_revision: number
  model_id: string
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'timed_out' | 'unknown'
  attempt: number
  parent_run_id: string | null
  created_at: string
  started_at: string | null
  finished_at: string | null
  deadline_at: string
  consented_at: string
  delivery_may_have_occurred: boolean
  error_code: string
  has_proposal: boolean
}

export interface CareerGenerationCapabilities {
  operation?:'rewrite'|''
  available: boolean
  reason: string
  models: { id: string; provider: string; model_name: string; destination: string }[]
}
