package types

import "time"

// The arm inputs contain only catalog evidence. This type is never accepted
// from an HTTP request as authority for a model call.
type CareerAnswerMemoryCandidate struct {
	EvidenceID string                      `json:"evidence_id"`
	Basis      CareerEvaluationMemoryBasis `json:"basis"`
	Text       string                      `json:"text"`
}

func (CareerAnswerMemoryCandidate) String() string { return "private memory candidate [redacted]" }

type CareerEvaluationAnswerPairIssue struct {
	ModelID        string `json:"model_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

type CareerEvaluationAnswerPairPrepare struct {
	RunID, CaseID, RequestKey                                                 string
	ModelID, ModelDigest, Provider, ModelName, Destination, CredentialBinding string
	RateQuote                                                                 *CareerAnswerUnitRate
}

func (CareerEvaluationAnswerPairPrepare) String() string {
	return "private evaluation answer selection [redacted]"
}

type CareerEvaluationAnswerPairView struct {
	ID         string            `json:"id"`
	RunID      string            `json:"run_id"`
	CaseID     string            `json:"case_id"`
	ModelID    string            `json:"model_id"`
	Native     *CareerAnswerView `json:"native"`
	OpenViking *CareerAnswerView `json:"openviking"`
	CreatedAt  time.Time         `json:"created_at"`
}

func (CareerEvaluationAnswerPairView) String() string {
	return "private evaluation answer pair [redacted]"
}
