package types

import (
	"errors"
	"time"
)

const (
	CareerCompositionMaxRecords       = 200
	CareerCompositionMaxRevisions     = 50
	CareerCompositionMaxSnapshotBytes = 1024 * 1024
	CareerCompositionMaxOwnerBytes    = 100 * 1024 * 1024
)

var ErrCareerCompositionInvalid = errors.New("invalid private composition draft")
var ErrCareerCompositionLimit = errors.New("private composition capacity limit reached")

// Baseline draft creation performs no generation and carries no model identity.
type CareerCompositionCreateWrite struct {
	ResumeStructureID string `json:"resume_structure_id"`
	ResumeRevision    int    `json:"resume_revision"`
	JobStructureID    string `json:"job_structure_id"`
	JobRevision       int    `json:"job_revision"`
	IdempotencyKey    string `json:"idempotency_key"`
}
type CareerCompositionCreate struct {
	Basis          CareerMatchBasis
	IdempotencyKey string
}
type CareerCompositionGroup struct {
	ID       string                 `json:"id"`
	Kind     string                 `json:"kind"`
	Members  []CareerStructureClaim `json:"members"`
	Eligible bool                   `json:"eligible"`
}
type CareerComposition struct {
	BoundaryReview      *CareerCompositionBoundaryReview `json:"boundary_review"`
	ID                  string                           `json:"id"`
	Basis               CareerMatchBasis                 `json:"basis"`
	Revision            int                              `json:"revision"`
	Stage               string                           `json:"stage"`
	CreatedAt           time.Time                        `json:"created_at"`
	UpdatedAt           time.Time                        `json:"updated_at"`
	Groups              []CareerCompositionGroup         `json:"groups"`
	BeforeOrder         []string                         `json:"before_order"`
	AfterOrder          []string                         `json:"after_order"`
	ReviewState         CareerMatchReviewState           `json:"review_state"`
	GenerationAvailable bool                             `json:"generation_available"`
	ExportAvailable     bool                             `json:"export_available"`
}
type CareerCompositionSummary struct {
	ID          string                 `json:"id"`
	Basis       CareerMatchBasis       `json:"basis"`
	Revision    int                    `json:"revision"`
	Stage       string                 `json:"stage"`
	CreatedAt   time.Time              `json:"created_at"`
	UpdatedAt   time.Time              `json:"updated_at"`
	ReviewState CareerMatchReviewState `json:"review_state"`
}
type CareerCompositionRevisionSummary struct {
	Revision  int       `json:"revision"`
	Stage     string    `json:"stage"`
	CreatedAt time.Time `json:"created_at"`
}

// Boundary reviews assert layout attribution only, not factual verification or
// permission to send source material to a model provider.
type CareerCompositionBlock struct {
	ID        string   `json:"id"`
	GroupIDs  []string `json:"group_ids"`
	Confirmed bool     `json:"confirmed"`
	Movable   bool     `json:"movable"`
}
type CareerCompositionBoundaryReview struct {
	ResumeID       string                   `json:"resume_id"`
	ResumeRevision int                      `json:"resume_revision"`
	ResumeBasis    CareerStructureBasis     `json:"resume_basis"`
	JobID          string                   `json:"job_id"`
	JobRevision    int                      `json:"job_revision"`
	JobBasis       CareerStructureBasis     `json:"job_basis"`
	Blocks         []CareerCompositionBlock `json:"blocks"`
}
type CareerCompositionReviewWrite struct {
	ExpectedRevision int                      `json:"expected_revision"`
	Blocks           []CareerCompositionBlock `json:"blocks"`
}
