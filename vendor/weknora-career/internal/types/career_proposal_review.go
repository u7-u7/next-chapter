package types

import "time"

// A review approves ordering only, not factual accuracy or complete resume coverage.
type CareerProposalDecision struct {
	BlockID string `json:"block_id"`
	Status  string `json:"status"`
	ClaimID string `json:"claim_id,omitempty"`
}
type CareerProposalReview struct {
	RunID     string                   `json:"run_id" gorm:"type:uuid;primaryKey"`
	Revision  int                      `json:"revision" gorm:"primaryKey"`
	TenantID  uint64                   `json:"-"`
	SubjectID string                   `json:"-"`
	Decisions []CareerProposalDecision `json:"decisions" gorm:"serializer:json;type:jsonb"`
	CreatedAt time.Time                `json:"created_at"`
}

func (CareerProposalReview) TableName() string { return "career_proposal_reviews" }

type CareerProposalReviewView struct {
	Operation          string                    `json:"operation,omitempty"`
	RewriteSuggestions []CareerRewriteSuggestion `json:"rewrite_suggestions,omitempty"`
	RenderedBlocks     []CareerApprovedTextBlock `json:"rendered_blocks,omitempty"`
	RenderedDigest     string                    `json:"rendered_digest,omitempty"`
	Review             CareerProposalReview      `json:"review"`
	CompositionID      string                    `json:"composition_id"`
	BoundaryRevision   int                       `json:"boundary_revision"`
	Groups             []CareerCompositionGroup  `json:"groups"`
	BeforeOrder        []string                  `json:"before_order"`
	AfterOrder         []string                  `json:"after_order"`
	CanApprove         bool                      `json:"can_approve"`
	Stale              bool                      `json:"stale"`
}
type CareerApprovedComposition struct {
	Operation        string           `json:"operation,omitempty"`
	BaseApprovedID   *string          `json:"base_approved_id,omitempty" gorm:"type:uuid"`
	RewriteJSON      []byte           `json:"-" gorm:"type:bytea"`
	RewriteDigest    string           `json:"rewrite_digest,omitempty"`
	RewriteByteSize  int64            `json:"-"`
	ID               string           `json:"id" gorm:"type:uuid;primaryKey"`
	TenantID         uint64           `json:"-"`
	SubjectID        string           `json:"-"`
	RunID            string           `json:"run_id" gorm:"type:uuid"`
	ReviewRevision   int              `json:"review_revision"`
	CompositionID    string           `json:"composition_id" gorm:"type:uuid"`
	BoundaryRevision int              `json:"boundary_revision"`
	Basis            CareerMatchBasis `json:"basis" gorm:"serializer:json;type:jsonb"`
	BlockOrder       []string         `json:"block_order" gorm:"serializer:json;type:jsonb"`
	RequestKey       string           `json:"-"`
	CreatedAt        time.Time        `json:"created_at"`
}

func (CareerApprovedComposition) TableName() string { return "career_approved_compositions" }
