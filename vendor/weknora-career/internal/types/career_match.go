package types

import (
	"errors"
	"time"
)

const (
	CareerMatchRubricVersion    = "reviewed-evidence-coverage-v1"
	CareerMatchMaxReports       = 200
	CareerMatchMaxRevisions     = 50
	CareerMatchMaxRequirements  = 200
	CareerMatchMaxEvidence      = 10
	CareerMatchMaxReasonRunes   = 2000
	CareerMatchMaxSnapshotBytes = 1024 * 1024
	CareerMatchMaxOwnerBytes    = 100 * 1024 * 1024
)

var (
	ErrCareerMatchInvalid = errors.New("invalid private evidence coverage review")
	ErrCareerMatchLimit   = errors.New("private evidence coverage capacity limit reached")
)

type CareerMatchPin struct {
	StructureID string               `json:"structure_id"`
	Revision    int                  `json:"revision"`
	Source      CareerStructureBasis `json:"source"`
}
type CareerMatchBasis struct {
	Resume CareerMatchPin `json:"resume"`
	Job    CareerMatchPin `json:"job"`
}
type CareerMatchCreateWrite struct {
	ResumeStructureID string `json:"resume_structure_id"`
	ResumeRevision    int    `json:"resume_revision"`
	JobStructureID    string `json:"job_structure_id"`
	JobRevision       int    `json:"job_revision"`
	IdempotencyKey    string `json:"idempotency_key"`
}
type CareerMatchAssessmentInput struct {
	RequirementID    string   `json:"requirement_id"`
	Weight           int      `json:"weight"`
	Status           string   `json:"status"`
	EvidenceClaimIDs []string `json:"evidence_claim_ids"`
	Reason           string   `json:"reason"`
}
type CareerMatchAssessment struct {
	CareerMatchAssessmentInput
	EarnedHalfUnits   int `json:"earned_half_units"`
	PossibleHalfUnits int `json:"possible_half_units"`
}
type CareerMatchReviewWrite struct {
	ExpectedRevision int                          `json:"expected_revision"`
	Assessments      []CareerMatchAssessmentInput `json:"assessments"`
}
type CareerMatchTotals struct {
	RequirementCount    int  `json:"requirement_count"`
	AssessedCount       int  `json:"assessed_count"`
	TotalWeight         int  `json:"total_weight"`
	UnknownWeight       int  `json:"unknown_weight"`
	EarnedHalfUnits     int  `json:"earned_half_units"`
	PossibleHalfUnits   int  `json:"possible_half_units"`
	ScoreBasisPoints    *int `json:"score_basis_points"`
	LowerBasisPoints    int  `json:"lower_basis_points"`
	UpperBasisPoints    int  `json:"upper_basis_points"`
	AssessedBasisPoints int  `json:"assessed_basis_points"`
}
type CareerMatchExclusion struct {
	ClaimID string `json:"claim_id"`
	Reason  string `json:"reason"`
}
type CareerMatchSelectionCounts struct {
	TotalJobClaims           int `json:"total_job_claims"`
	EligibleRequirementCount int `json:"eligible_requirement_count"`
	ExcludedCount            int `json:"excluded_count"`
	PendingCount             int `json:"pending_count"`
	RejectedCount            int `json:"rejected_count"`
	ConfirmedOtherCount      int `json:"confirmed_other_count"`
}
type CareerMatchSelection struct {
	CareerMatchSelectionCounts
	Excluded []CareerMatchExclusion `json:"excluded"`
}

// Content is immutable. ReviewState below is fresh read-time metadata and is
// never stored in or confused with this historical reviewer decision.
type CareerMatchContent struct {
	RubricVersion string                  `json:"rubric_version"`
	Assessments   []CareerMatchAssessment `json:"assessments"`
	Totals        CareerMatchTotals       `json:"totals"`
	Selection     CareerMatchSelection    `json:"selection"`
}
type CareerMatchReviewState struct {
	ResumeCurrentRevision int  `json:"resume_current_revision"`
	JobCurrentRevision    int  `json:"job_current_revision"`
	ResumeChanged         bool `json:"resume_changed"`
	JobChanged            bool `json:"job_changed"`
}
type CareerMatchReport struct {
	ID        string           `json:"id"`
	Basis     CareerMatchBasis `json:"basis"`
	Revision  int              `json:"revision"`
	CreatedAt time.Time        `json:"created_at"`
	UpdatedAt time.Time        `json:"updated_at"`
	CareerMatchContent
	ReviewState CareerMatchReviewState `json:"review_state"`
}
type CareerMatchSummary struct {
	ID              string                     `json:"id"`
	Basis           CareerMatchBasis           `json:"basis"`
	Revision        int                        `json:"revision"`
	CreatedAt       time.Time                  `json:"created_at"`
	UpdatedAt       time.Time                  `json:"updated_at"`
	RubricVersion   string                     `json:"rubric_version"`
	Totals          CareerMatchTotals          `json:"totals"`
	SelectionCounts CareerMatchSelectionCounts `json:"selection_counts"`
	ReviewState     CareerMatchReviewState     `json:"review_state"`
}
type CareerMatchRevisionSummary struct {
	Revision      int               `json:"revision"`
	CreatedAt     time.Time         `json:"created_at"`
	RubricVersion string            `json:"rubric_version"`
	Totals        CareerMatchTotals `json:"totals"`
}

// Internal types contain already-authorized pinned structure snapshots, not
// authority accepted from HTTP input. Repository always rechecks them live.
type CareerMatchSources struct {
	Resume                *CareerStructure
	Job                   *CareerStructure
	ResumeCurrentRevision int
	JobCurrentRevision    int
}
type CareerMatchCreate struct {
	Basis          CareerMatchBasis
	Content        CareerMatchContent
	IdempotencyKey string // opaque SHA256, never raw owner input
}
