/** Frozen D1 contract: docs/career/API_CONTRACT.md. No client ownership fields. */
export type CareerRouteId = 'dashboard' | 'profile' | 'resumes' | 'resume-analysis' | 'resume-editor' | 'jobs' | 'match' | 'interview' | 'roadmap' | 'progress' | 'applications' | 'knowledge' | 'memory' | 'evaluation' | 'settings'
export type CareerModuleStatus = 'foundation' | 'planned' | 'available' | 'unavailable'
export interface CareerCapabilities {
  api_version: string
  stage: string
  native_context: boolean
  openviking_context: boolean
  modules: { id: CareerRouteId; route: string; status: CareerModuleStatus; reason: string }[]
}
export interface CareerProfileWrite {
  expected_revision: number
  display_name: string
  education_level: string
  graduation_year: number | null
  city: string
  experience_summary: string
  skills: string[]
  preferred_locations: string[]
}
export interface CareerProfile extends Omit<CareerProfileWrite, 'expected_revision'> {
  id: string
  revision: number
  created_at: string
  updated_at: string
}
export interface CareerGoalCreate {
  title: string
  target_role: string
  target_date: string | null
  priority: 'high' | 'medium' | 'low'
  status: 'active' | 'paused' | 'completed'
  notes: string
}
export interface CareerGoal extends CareerGoalCreate {
  id: string
  revision: number
  created_at: string
  updated_at: string
}
export type CareerGoalUpdate = CareerGoalCreate & { expected_revision: number }
export interface CareerDashboard {
  profile_exists: boolean
  goal_count: number
  active_goal_count: number
  resume_count: number | null
  application_count: number | null
  completed_interview_count: number | null
  learning_checkin_count: number | null
}
export interface CareerResult<T> { success: boolean; data: T }
export interface CareerListResult<T> extends CareerResult<T[]> { total: number }

/** D2 private staging contract. No native KB/source IDs or client owner fields. */
export type CareerDocumentKind = 'resume' | 'job'
export interface CareerDocument {
  id: string
  kind: CareerDocumentKind
  title: string
  company: string
  location: string
  revision: number
  current_version_id: string
  version_count: number
  created_at: string
  updated_at: string
}
export interface CareerDocumentVersion {
  id: string
  document_id: string
  version_number: number
  title: string
  company: string
  location: string
  source_kind: 'file' | 'manual'
  file_name: string
  media_type: string
  byte_size: number
  sha256: string
  extraction_status: 'not_started' | 'provided'
  parser_id: string | null
  extracted_text: string | null
  error_code: string | null
  created_at: string
}
export interface CareerDocumentDetail { document: CareerDocument; versions: CareerDocumentVersion[] }
export interface CareerDocumentMutation { document: CareerDocument; version: CareerDocumentVersion; replayed: boolean }
export interface CareerJobWrite {
  title: string
  company: string
  location: string
  text: string
  idempotency_key: string
}
export type CareerJobUpdate = CareerJobWrite & { expected_revision: number }

/** Persisted native-reader tasks; success is text extraction, not resume diagnosis. */
export type CareerExtractionStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'timed_out'
export interface CareerExtractionCapabilities {
  configured: boolean
  ready: boolean
  parser_version: string
  timeout_seconds: number
  max_attempts: number
  max_active_runs: number
  reason: string | null
}
export interface CareerExtractionRun {
  id: string
  document_kind: CareerDocumentKind
  document_id: string
  version_id: string
  source_sha256: string
  parser_version: string
  status: CareerExtractionStatus
  attempt: number
  parent_run_id: string | null
  created_at: string
  started_at: string | null
  finished_at: string | null
  deadline_at: string
  timeout_seconds: number
  error: { code: string; retryable: boolean; safe_message: string } | null
  has_output: boolean
  events: { state: CareerExtractionStatus; at: string; code: string | null }[]
}
export interface CareerSourceBlock {
  start: number
  end: number
  locator: {
    type: string
    page?: number
    bbox?: number[]
    block?: number
    start?: number
    end?: number
    mapping?: string
    partial?: boolean
    source_id?: string
    source_hash?: string
    quote?: string
  }
}
export interface CareerExtractionOutput {
  markdown: string
  source_blocks: CareerSourceBlock[]
  metadata: Record<string, string>
}

export type CareerClaimKind = 'education' | 'experience' | 'project' | 'skill' | 'jd_requirement' | 'unclassified'
export type CareerClaimField = 'statement' | 'institution' | 'degree' | 'major' | 'organization' | 'role' | 'name' | 'description' | 'skill_name' | 'requirement'
export type CareerClaimStatus = 'proposed' | 'confirmed' | 'rejected'
export interface CareerEvidenceInput { start: number; end: number }
export interface CareerEvidence extends CareerEvidenceInput {
  quote: string; quote_sha256: string; locators: CareerSourceBlock['locator'][]; coverage: 'full' | 'partial' | 'unknown'
}
export interface CareerClaimInput {
  id: string; group_id: string; kind: CareerClaimKind; field: CareerClaimField; value: string; status: CareerClaimStatus; evidence: CareerEvidenceInput[]
}
export interface CareerClaim extends Omit<CareerClaimInput, 'evidence'> {
  origin: 'source_literal' | 'manual'; evidence: CareerEvidence[]; evidence_use: 'support' | 'context' | 'none'; rule_id: string | null
}
export interface CareerStructureBasis {
  document_id: string; version_id: string; document_kind: CareerDocumentKind; source_sha256: string; text_sha256: string;
  source_provenance: 'extracted_resume' | 'provided_job_text' | 'extracted_job'; extraction_run_id: string | null; parser_version: string | null;
  schema_version: string; ruleset_version: string
}
export interface CareerStructure {
  id: string; basis: CareerStructureBasis; revision: number; created_at: string; updated_at: string;
  claims: CareerClaim[]; diagnostics: { code: string; claim_id: string | null; message: string }[]
}
export interface CareerStructureSummary {
  id: string; basis: CareerStructureBasis; revision: number; created_at: string; updated_at: string; claim_count: number; confirmed_count: number
}
export interface CareerStructureRevision { revision: number; created_at: string; claim_count: number; confirmed_count: number }

export interface CareerResumeDiagnosisReviewPin { structure_id: string; revision: number }
export interface CareerResumeDiagnosisWrite { extraction_run_id: string; review?: CareerResumeDiagnosisReviewPin }
export interface CareerResumeDiagnosisFinding {
  id: string; code: string; category: 'structure' | 'clarity' | 'evidence' | 'review'; message: string
  claim_id: string | null; evidence: CareerEvidence[]
}
export interface CareerResumeDiagnosis {
  protocol_version: 'career-resume-diagnosis/v1'; ruleset_version: 'resume-evidence-checks-v1'; mode: 'local_rules'
  basis: CareerStructureBasis; review: CareerResumeDiagnosisReviewPin | null
  text_runes: number; scanned_runes: number; finding_count: number; truncated: boolean
  proposed_count: number; confirmed_count: number; rejected_count: number
  sections: { kind: 'education' | 'experience_or_project' | 'skill'; state: 'identified' | 'heading_only' | 'not_identified' }[]
  findings: CareerResumeDiagnosisFinding[]
}

export type CareerMatchStatus = 'supported' | 'partial' | 'gap' | 'unknown'
export interface CareerMatchPin { structure_id: string; revision: number; source: CareerStructureBasis }
export interface CareerMatchBasis { resume: CareerMatchPin; job: CareerMatchPin }
export interface CareerMatchCreate { resume_structure_id: string; resume_revision: number; job_structure_id: string; job_revision: number; idempotency_key: string }
export interface CareerMatchAssessmentInput { requirement_id: string; weight: number; status: CareerMatchStatus; evidence_claim_ids: string[]; reason: string }
export interface CareerMatchAssessment extends CareerMatchAssessmentInput { earned_half_units: number; possible_half_units: number }
export interface CareerMatchTotals {
  requirement_count: number; assessed_count: number; total_weight: number; unknown_weight: number;
  earned_half_units: number; possible_half_units: number; score_basis_points: number | null;
  lower_basis_points: number; upper_basis_points: number; assessed_basis_points: number
}
export interface CareerMatchSelectionCounts { total_job_claims: number; eligible_requirement_count: number; excluded_count: number; pending_count: number; rejected_count: number; confirmed_other_count: number }
export interface CareerMatchSelection extends CareerMatchSelectionCounts { excluded: { claim_id: string; reason: 'pending' | 'rejected' | 'confirmed_other' }[] }
export interface CareerMatchReviewState { resume_current_revision: number; job_current_revision: number; resume_changed: boolean; job_changed: boolean }
export interface CareerMatchReport {
  id: string; basis: CareerMatchBasis; revision: number; created_at: string; updated_at: string; rubric_version: string;
  assessments: CareerMatchAssessment[]; totals: CareerMatchTotals; selection: CareerMatchSelection; review_state: CareerMatchReviewState
}
export interface CareerMatchSummary {
  id: string; basis: CareerMatchBasis; revision: number; created_at: string; updated_at: string; rubric_version: string;
  totals: CareerMatchTotals; selection_counts: CareerMatchSelectionCounts; review_state: CareerMatchReviewState
}
export interface CareerMatchRevision { revision: number; created_at: string; rubric_version: string; totals: CareerMatchTotals }

export interface CareerCompositionBlock { id: string; group_ids: string[]; confirmed: boolean; movable: boolean }
export interface CareerCompositionBoundaryReview { resume_id: string; resume_revision: number; resume_basis: CareerStructureBasis; job_id: string; job_revision: number; job_basis: CareerStructureBasis; blocks: CareerCompositionBlock[] }
export interface CareerCompositionSummary { id: string; basis: CareerMatchBasis; revision: number; stage: 'baseline' | 'boundary_reviewed'; created_at: string; updated_at: string; review_state: CareerMatchReviewState }
export interface CareerComposition extends CareerCompositionSummary { boundary_review: CareerCompositionBoundaryReview | null; groups: { id: string; kind: string; members: CareerClaim[]; eligible: boolean }[]; before_order: string[]; after_order: string[]; generation_available: boolean; export_available: boolean }
export interface CareerCompositionRevision { revision: number; stage: 'baseline' | 'boundary_reviewed'; created_at: string }

/** Independent whole-extracted-resume model diagnosis; never replaces local rules. */
export interface CareerDiagnosisProfile { context_window: number; max_input_bytes: number; core_bytes: number; max_output_tokens: number }
export interface CareerDiagnosisRange { start: number; end: number }
export interface CareerDiagnosisPlan { protocol: string; text_runes: number; text_bytes: number; text_sha256: string; cores: CareerDiagnosisRange[]; review_cores: CareerDiagnosisRange[]; review_runes: number; review_bytes: number; review_text_sha256: string; max_calls: number }
export interface CareerDiagnosisChoice { id: string; provider: string; model_name: string; destination: string; profile: CareerDiagnosisProfile }
export interface CareerDiagnosisCapabilities { available: boolean; reason: string; models: CareerDiagnosisChoice[] }
export interface CareerDiagnosisCreateWrite { extraction_run_id: string; review?: CareerResumeDiagnosisReviewPin; model_id: string; idempotency_key: string }
export interface CareerDiagnosisEvidence extends CareerEvidence { kind: 'original' | 'user_review'; review_id?: string; review_revision?: number }
export interface CareerDiagnosisFinding { id: string; call_id: string; category: 'structure' | 'clarity' | 'evidence' | 'consistency'; message: string; suggestion: string; scope: 'source' | 'document'; evidence: CareerDiagnosisEvidence[]; semantic_support: 'not_verified' }
export interface CareerDiagnosisCallView { id: string; kind: 'leaf' | 'summary'; channel: 'original' | 'user_review' | 'aggregate'; position: number; core: CareerDiagnosisRange | null; children: string[]; status: string; safe_code: string; delivery_may_have_occurred: boolean; summary: string; created_at: string; finished_at: string | null }
export interface CareerDiagnosisReport { id: string; basis: CareerStructureBasis; review: CareerResumeDiagnosisReviewPin | null; review_text: string; model: CareerDiagnosisChoice; plan: CareerDiagnosisPlan; status: string; coverage_complete: boolean; completed_runes: number; completed_review_runes: number; unknown_calls: number; calls: CareerDiagnosisCallView[]; summary: string; review_revision: number; created_at: string; expires_at: string }
export interface CareerDiagnosisIntentView { id: string; report_id: string; call_id: string; model: CareerDiagnosisChoice; messages?: { role: string; content: string }[]; exact_payload?: unknown; created_at: string; expires_at: string; consumed: boolean }
export interface CareerDiagnosisDecision { finding_id: string; status: 'pending' | 'accepted' | 'dismissed' }
export interface CareerDiagnosisReview { report_id: string; revision: number; decisions: CareerDiagnosisDecision[]; created_at: string }
