package types

import (
	"encoding/json"
	"errors"
	"time"
)

const (
	CareerEvaluationAlgorithmV1      = "career-catalog-eval-v1"
	CareerEvaluationAlgorithm        = CareerEvaluationAlgorithmV1
	CareerEvaluationOrigin           = "manual_observation"
	CareerEvaluationMaxDatasets      = 20
	CareerEvaluationMaxRevisions     = 100
	CareerEvaluationMaxEvidence      = 100
	CareerEvaluationMaxCases         = 50
	CareerEvaluationMaxObservations  = 100
	CareerEvaluationMaxResults       = 100
	CareerEvaluationMaxCitations     = 50
	CareerEvaluationMaxSpanRunes     = 4000
	CareerEvaluationMaxQuestionRunes = 2000
	CareerEvaluationMaxAnswerRunes   = 8000
	CareerEvaluationMaxTitleRunes    = 200
	CareerEvaluationMaxProviderRunes = 100
	CareerEvaluationMaxLatencyMS     = 86400000
	CareerEvaluationMaxRequestBytes  = 2 * 1024 * 1024
	CareerEvaluationMaxSnapshotBytes = 4 * 1024 * 1024
	CareerEvaluationMaxOwnerBytes    = 100 * 1024 * 1024
	CareerEvaluationMaxReceipts      = 10000
)

var ErrCareerEvaluationInvalid = errors.New("invalid private evaluation")
var ErrCareerEvaluationLimit = errors.New("private evaluation capacity exceeded")

// Public inputs never accept source hashes, quotes, owner or trusted provider claims.
// ExtractionRunID is omitted for sources that do not require extraction. Explicit
// JSON null is invalid here; reported_latency_ms below is the only nullable input.
type CareerEvaluationEvidenceInput struct {
	ID              string                     `json:"id"`
	DocumentKind    string                     `json:"document_kind"`
	DocumentID      string                     `json:"document_id"`
	VersionID       string                     `json:"version_id"`
	ExtractionRunID *string                    `json:"extraction_run_id,omitempty"`
	Start           int                        `json:"start"`
	End             int                        `json:"end"`
	SourceKind      string                     `json:"source_kind,omitempty"`
	MemoryRef       *CareerEvaluationMemoryRef `json:"memory_ref,omitempty"`
}
type CareerEvaluationMemoryRef struct {
	MemoryID string `json:"memory_id"`
	Revision int64  `json:"revision"`
}
type CareerEvaluationMemoryBasis struct {
	MemoryID      string `json:"memory_id"`
	Revision      int64  `json:"revision"`
	ContentSHA256 string `json:"content_sha256"`
}

// Memory catalog units are whole immutable snapshots, never pretend documents.
// The legacy branch retains its original field order and bytes for receipts.
func (in CareerEvaluationEvidenceInput) MarshalJSON() ([]byte, error) {
	if in.SourceKind == "memory" {
		return json.Marshal(struct {
			ID         string                     `json:"id"`
			SourceKind string                     `json:"source_kind"`
			MemoryRef  *CareerEvaluationMemoryRef `json:"memory_ref"`
		}{in.ID, in.SourceKind, in.MemoryRef})
	}
	type legacy CareerEvaluationEvidenceInput
	return json.Marshal(legacy(in))
}

type CareerEvaluationCase struct {
	ID                  string   `json:"id"`
	Question            string   `json:"question"`
	AnnotationState     string   `json:"annotation_state"` // unlabeled | human_confirmed
	RelevantEvidenceIDs []string `json:"relevant_evidence_ids"`
	ReferenceAnswer     string   `json:"reference_answer"` // empty means absent, not an answer score
}
type CareerEvaluationDatasetContent struct {
	Title    string                          `json:"title"`
	Evidence []CareerEvaluationEvidenceInput `json:"evidence"`
	Cases    []CareerEvaluationCase          `json:"cases"`
}

// Server re-resolves all fields at the source boundary; this DTO is not a capability.
// Duplicate units use document/version + resolved TextSHA256 + [Start,End), NOT run ID.
type CareerEvaluationEvidence struct {
	CareerEvaluationEvidenceInput
	Basis       CareerStructureBasis         `json:"basis"`
	Quote       string                       `json:"quote"`
	QuoteSHA256 string                       `json:"quote_sha256"`
	Locators    []SourceLocator              `json:"locators"`
	MemoryBasis *CareerEvaluationMemoryBasis `json:"memory_basis,omitempty"`
}

func (in CareerEvaluationEvidence) MarshalJSON() ([]byte, error) {
	if in.SourceKind == "memory" {
		return json.Marshal(struct {
			ID          string                       `json:"id"`
			SourceKind  string                       `json:"source_kind"`
			MemoryRef   *CareerEvaluationMemoryRef   `json:"memory_ref"`
			MemoryBasis *CareerEvaluationMemoryBasis `json:"memory_basis"`
			Quote       string                       `json:"quote"`
			QuoteSHA256 string                       `json:"quote_sha256"`
			Locators    []SourceLocator              `json:"locators"`
		}{in.ID, in.SourceKind, in.MemoryRef, in.MemoryBasis, in.Quote, in.QuoteSHA256, in.Locators})
	}
	type legacyInput CareerEvaluationEvidenceInput
	return json.Marshal(struct {
		legacyInput
		Basis       CareerStructureBasis         `json:"basis"`
		Quote       string                       `json:"quote"`
		QuoteSHA256 string                       `json:"quote_sha256"`
		Locators    []SourceLocator              `json:"locators"`
		MemoryBasis *CareerEvaluationMemoryBasis `json:"memory_basis,omitempty"`
	}{legacyInput(in.CareerEvaluationEvidenceInput), in.Basis, in.Quote, in.QuoteSHA256, in.Locators, in.MemoryBasis})
}

type CareerEvaluationDatasetSnapshot struct {
	ID        string                     `json:"id"`
	Revision  int64                      `json:"revision"`
	Title     string                     `json:"title"`
	Evidence  []CareerEvaluationEvidence `json:"evidence"`
	Cases     []CareerEvaluationCase     `json:"cases"`
	CreatedAt time.Time                  `json:"created_at"`
	UpdatedAt time.Time                  `json:"updated_at"`
}
type CareerEvaluationSourceState struct {
	Changed bool `json:"changed"`
}
type CareerEvaluationDatasetView struct {
	CareerEvaluationDatasetSnapshot
	SourceState CareerEvaluationSourceState `json:"source_state"`
}
type CareerEvaluationDatasetSummary struct {
	ID            string    `json:"id"`
	Revision      int64     `json:"revision"`
	Title         string    `json:"title"`
	EvidenceCount int       `json:"evidence_count"`
	CaseCount     int       `json:"case_count"`
	UpdatedAt     time.Time `json:"updated_at"`
}
type CareerEvaluationRevisionSummary struct {
	Revision  int64     `json:"revision"`
	CreatedAt time.Time `json:"created_at"`
}
type CareerEvaluationCitation struct {
	AnswerStart int                            `json:"answer_start"`
	AnswerEnd   int                            `json:"answer_end"`
	EvidenceID  string                         `json:"evidence_id"`
	Support     string                         `json:"support"` // unreviewed | supported | unsupported (human judgment)
	Source      *CareerEvaluationGeneratedSpan `json:"source_span,omitempty"`
}

type CareerEvaluationGeneratedSpan struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Quote string `json:"quote"`
}

// A reviewer supplies only the selected saved answer and decisions in original
// citation order. The server reconstructs the answer and all evidence spans.
type CareerEvaluationGeneratedReview struct {
	AnswerID string   `json:"answer_id"`
	Support  []string `json:"support"`
}

type CareerEvaluationGeneratedAnswer struct {
	AnswerID      string                    `json:"answer_id"`
	PairID        string                    `json:"pair_id"`
	ModelID       string                    `json:"model_id"`
	ModelName     string                    `json:"model_name"`
	OutputDigest  string                    `json:"output_digest"`
	Status        string                    `json:"status"`
	TokenUsage    *CareerAnswerTokenCounts  `json:"token_usage,omitempty"`
	EstimatedCost *CareerAnswerCostEstimate `json:"estimated_cost,omitempty"`
}

// All fields are required. Not-observed requires a reason and empty data fields;
// observed requires reason="". Latency null means absent, never measured by server.
type CareerEvaluationCaseObservation struct {
	CaseID               string                           `json:"case_id"`
	State                string                           `json:"state"`  // observed | not_observed
	Reason               string                           `json:"reason"` // "" | not_attempted | output_unavailable | manually_omitted
	RetrievedEvidenceIDs []string                         `json:"retrieved_evidence_ids"`
	Answer               string                           `json:"answer"`
	Citations            []CareerEvaluationCitation       `json:"citations"`
	ReportedLatencyMS    *int64                           `json:"reported_latency_ms"`
	GeneratedReview      *CareerEvaluationGeneratedReview `json:"generated_review,omitempty"`
	GeneratedAnswer      *CareerEvaluationGeneratedAnswer `json:"generated_answer,omitempty"`
}
type CareerEvaluationObservationContent struct {
	DatasetRevision int64                             `json:"dataset_revision"`
	K               int                               `json:"k"`
	ProviderLabel   string                            `json:"provider_label"` // unverified inert user text, not a provider selector
	Cases           []CareerEvaluationCaseObservation `json:"cases"`
}

// RetrievalRef selects a persisted retrieval arm. It does not attest the
// source of a manually entered answer or an annotator's judgment.
type CareerEvaluationRetrievalRef struct {
	RunID string `json:"run_id"`
	Arm   string `json:"arm"` // native | openviking
}

type CareerEvaluationRetrievalBinding struct {
	CareerEvaluationRetrievalRef
	PayloadDigest string `json:"payload_digest"`
}

// Exact per-case counts remain integers. Value is a derived display ratio, never
// a replacement for numerator/denominator or a model-estimated correctness score.
type CareerEvaluationRatio struct {
	Numerator   int64   `json:"numerator"`
	Denominator int64   `json:"denominator"`
	Value       float64 `json:"value"`
}
type CareerEvaluationCitationMetrics struct {
	Total            int                    `json:"total"`
	Resolved         int                    `json:"resolved"` // validated reference invariant, not semantic accuracy
	Supported        int                    `json:"supported"`
	Unsupported      int                    `json:"unsupported"`
	Unreviewed       int                    `json:"unreviewed"`
	SupportPrecision *CareerEvaluationRatio `json:"support_precision"`
	JudgmentCoverage *CareerEvaluationRatio `json:"judgment_coverage"`
}
type CareerEvaluationCaseMetrics struct {
	CaseID            string                          `json:"case_id"`
	Eligible          bool                            `json:"eligible"`
	IneligibleReason  string                          `json:"ineligible_reason"` // "" | not_observed | unlabeled | no_relevant_gold
	ReturnedCount     int                             `json:"returned_count"`
	EvaluatedCount    int                             `json:"evaluated_count"`
	GoldenCount       int                             `json:"golden_count"`
	HitCount          int                             `json:"hit_count"`
	PrecisionAtK      *CareerEvaluationRatio          `json:"precision_at_k"`
	RecallAtK         *CareerEvaluationRatio          `json:"recall_at_k"`
	ReciprocalRankAtK *CareerEvaluationRatio          `json:"reciprocal_rank_at_k"`
	Citations         CareerEvaluationCitationMetrics `json:"citations"`
}
type CareerEvaluationMacroMetrics struct {
	EligibleCases int      `json:"eligible_cases"`
	PrecisionAtK  *float64 `json:"precision_at_k"`
	RecallAtK     *float64 `json:"recall_at_k"`
	MRRAtK        *float64 `json:"mrr_at_k"`
}
type CareerEvaluationLatencySummary struct {
	Provenance string   `json:"provenance"` // reported_unverified
	Count      int      `json:"count"`
	MinMS      *int64   `json:"min_ms"`
	MaxMS      *int64   `json:"max_ms"`
	MeanMS     *float64 `json:"mean_ms"`
}
type CareerEvaluationReport struct {
	AlgorithmVersion    string                          `json:"algorithm_version"`
	K                   int                             `json:"k"`
	TotalCases          int                             `json:"total_cases"`
	ObservedCases       int                             `json:"observed_cases"`
	NotObservedCases    int                             `json:"not_observed_cases"`
	UnlabeledCases      int                             `json:"unlabeled_cases"` // annotation counts independent of observed state
	ConfirmedEmptyCases int                             `json:"confirmed_empty_cases"`
	Cases               []CareerEvaluationCaseMetrics   `json:"cases"` // frozen dataset order
	Macro               CareerEvaluationMacroMetrics    `json:"macro"`
	PooledCitations     CareerEvaluationCitationMetrics `json:"pooled_citations"`
	Latency             CareerEvaluationLatencySummary  `json:"latency"`
}
type CareerEvaluationObservation struct {
	ID                   string `json:"id"`
	DatasetID            string `json:"dataset_id"`
	Origin               string `json:"origin"`
	ProviderVerification string `json:"provider_verification"` // user_reported_unverified
	CareerEvaluationObservationContent
	Report    CareerEvaluationReport            `json:"report"`
	CreatedAt time.Time                         `json:"created_at"`
	Retrieval *CareerEvaluationRetrievalBinding `json:"retrieval,omitempty"`
}
type CareerEvaluationObservationView struct {
	CareerEvaluationObservation
	SourceState CareerEvaluationSourceState `json:"source_state"`
}
type CareerEvaluationObservationSummary struct {
	ID                   string                            `json:"id"`
	DatasetRevision      int64                             `json:"dataset_revision"`
	Origin               string                            `json:"origin"`
	ProviderLabel        string                            `json:"provider_label"`
	ProviderVerification string                            `json:"provider_verification"`
	AlgorithmVersion     string                            `json:"algorithm_version"`
	K                    int                               `json:"k"`
	CreatedAt            time.Time                         `json:"created_at"`
	Retrieval            *CareerEvaluationRetrievalBinding `json:"retrieval,omitempty"`
}
type CareerEvaluationDatasetCreateWrite struct {
	CareerEvaluationDatasetContent
	ExplicitConfirm bool   `json:"explicit_confirm"`
	IdempotencyKey  string `json:"idempotency_key"`
}
type CareerEvaluationDatasetEditWrite struct {
	CareerEvaluationDatasetContent
	ExpectedRevision int64  `json:"expected_revision"`
	ExplicitConfirm  bool   `json:"explicit_confirm"`
	IdempotencyKey   string `json:"idempotency_key"`
}
type CareerEvaluationDatasetDeleteWrite struct {
	ExpectedRevision int64  `json:"expected_revision"`
	IdempotencyKey   string `json:"idempotency_key"`
}
type CareerEvaluationObservationWrite struct {
	CareerEvaluationObservationContent
	ExplicitConfirm bool                          `json:"explicit_confirm"`
	IdempotencyKey  string                        `json:"idempotency_key"`
	RetrievalRef    *CareerEvaluationRetrievalRef `json:"retrieval_ref,omitempty"`
}
type CareerEvaluationObservationDeleteWrite struct {
	IdempotencyKey string `json:"idempotency_key"`
}

// Internal commands are never direct HTTP bindings. RequestKey is a scoped service
// hash of the canonical idempotency UUID; Now is server time, excluded from fingerprint.
type CareerEvaluationDatasetCreate struct {
	Content    CareerEvaluationDatasetContent
	RequestKey string
	Now        time.Time
}
type CareerEvaluationDatasetEdit struct {
	Content          CareerEvaluationDatasetContent
	ExpectedRevision int64
	RequestKey       string
	Now              time.Time
}
type CareerEvaluationDatasetDelete struct {
	ExpectedRevision int64
	RequestKey       string
}
type CareerEvaluationObservationCreate struct {
	Content      CareerEvaluationObservationContent
	RequestKey   string
	Now          time.Time
	RetrievalRef *CareerEvaluationRetrievalRef `json:"RetrievalRef,omitempty"`
}
type CareerEvaluationObservationDelete struct{ RequestKey string }

type CareerEvaluationPairedReplayView struct {
	Dataset    *CareerEvaluationDatasetView     `json:"dataset"`
	Run        *CareerEvaluationRun             `json:"run"`
	Native     *CareerEvaluationObservationView `json:"native"`
	OpenViking *CareerEvaluationObservationView `json:"openviking"`
}
