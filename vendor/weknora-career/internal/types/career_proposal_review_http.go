package types

// Writes intentionally contain no owner, source text, ordering or authority digests.
type CareerProposalReviewWrite struct {
	ExpectedOperation      string                   `json:"expected_operation,omitempty"`
	ExpectedReviewRevision int                      `json:"expected_review_revision"`
	Decisions              []CareerProposalDecision `json:"decisions"`
}
type CareerProposalApproveWrite struct {
	ExpectedOperation string `json:"expected_operation,omitempty"`
	ReviewRevision    int    `json:"review_revision"`
	ExplicitConfirm   bool   `json:"explicit_confirm"`
	IdempotencyKey    string `json:"idempotency_key"`
}
