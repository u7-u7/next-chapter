package types

// Candidate aliases are local to the exact messages for each retrieval arm.
type CareerEvaluationAnswerCandidate struct {
	CandidateID string `json:"candidate_id"`
	EvidenceID  string `json:"evidence_id"`
}

type CareerEvaluationAnswerArm struct {
	Status         string                            `json:"status"` // prepared | no_evidence | not_observed
	RetrievalState string                            `json:"retrieval_state"`
	Messages       []CareerAnswerWireMessage         `json:"messages"`
	Candidates     []CareerEvaluationAnswerCandidate `json:"candidates"`
	PayloadDigest  string                            `json:"payload_digest,omitempty"`
	EvidenceDigest string                            `json:"evidence_digest,omitempty"`
}

// CareerEvaluationAnswerInputs describes immutable historical inputs. The
// preview contains no recipient selection, send grant or provider result.
type CareerEvaluationAnswerInputs struct {
	RunID           string                    `json:"run_id"`
	CaseID          string                    `json:"case_id"`
	DatasetRevision int64                     `json:"dataset_revision"`
	RunDigest       string                    `json:"run_digest"`
	ProtocolVersion string                    `json:"protocol_version"`
	ProtocolDigest  string                    `json:"protocol_digest"`
	Temperature     float32                   `json:"temperature"`
	MaxTokens       int                       `json:"max_tokens"`
	CacheRetention  string                    `json:"cache_retention"`
	Native          CareerEvaluationAnswerArm `json:"native"`
	OpenViking      CareerEvaluationAnswerArm `json:"openviking"`
}

func (CareerEvaluationAnswerInputs) String() string {
	return "private evaluation answer inputs [redacted]"
}
