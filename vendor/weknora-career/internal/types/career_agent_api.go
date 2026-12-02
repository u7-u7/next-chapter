package types

import (
	"encoding/json"
	"time"
)

type CareerAgentStart struct {
	Question   string                           `json:"question"`
	ModelID    string                           `json:"model_id"`
	Selections []CareerKnowledgeSearchSelection `json:"selections"`
	QueryIDs   []string                         `json:"query_ids"`
}
type CareerAgentCapabilities struct {
	Available bool                          `json:"available"`
	Reason    string                        `json:"reason"`
	Models    []CareerPreferenceModelChoice `json:"models"`
	MaxSteps  int                           `json:"max_steps"`
}
type CareerAgentSummary struct {
	ID         string    `json:"id"`
	Question   string    `json:"question"`
	ModelID    string    `json:"model_id"`
	Status     string    `json:"status"`
	Revision   int64     `json:"revision"`
	HeadStepID *string   `json:"head_step_id"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
type CareerAgentStepSummary struct {
	ID                      string          `json:"id"`
	Number                  int             `json:"number"`
	SessionRevision         int64           `json:"session_revision"`
	Status                  string          `json:"status"`
	ErrorCode               string          `json:"error_code"`
	Outcome                 string          `json:"outcome"`
	DeliveryMayHaveOccurred bool            `json:"delivery_may_have_occurred"`
	CreatedAt               time.Time       `json:"created_at"`
	ExpiresAt               time.Time       `json:"expires_at"`
	CompletedAt             *time.Time      `json:"completed_at"`
	Output                  json.RawMessage `json:"output"`
	Observed                json.RawMessage `json:"observed"`
}
type CareerAgentStepView struct {
	CareerAgentStepSummary
	ModelID        string                    `json:"model_id"`
	Provider       string                    `json:"provider"`
	ModelName      string                    `json:"model_name"`
	Destination    string                    `json:"destination"`
	Messages       []CareerAnswerWireMessage `json:"messages"`
	PayloadDigest  string                    `json:"payload_digest"`
	EvidenceDigest string                    `json:"evidence_digest"`
	ProtocolDigest string                    `json:"protocol_digest"`
}
type CareerAgentView struct {
	CareerAgentSummary
	Selections []CareerKnowledgeSearchSelection `json:"selections"`
	QueryIDs   []string                         `json:"query_ids"`
	Steps      []CareerAgentStepSummary         `json:"steps"`
	Head       *CareerAgentStepView             `json:"head"`
	Citations  []CareerNativeIndexHit           `json:"citations"`
}

func (CareerAgentSummary) String() string       { return "private research summary [redacted]" }
func (CareerAgentSummary) GoString() string     { return "private research summary [redacted]" }
func (CareerAgentStepSummary) String() string   { return "private research history [redacted]" }
func (CareerAgentStepSummary) GoString() string { return "private research history [redacted]" }
func (CareerAgentStepView) String() string      { return "private research disclosure [redacted]" }
func (CareerAgentStepView) GoString() string    { return "private research disclosure [redacted]" }
func (CareerAgentView) String() string          { return "private research view [redacted]" }
func (CareerAgentView) GoString() string        { return "private research view [redacted]" }

// Reconstruct only from a server-owned persisted row. Public responses never
// include this lease or credential/send binding; this grants no authority alone.
func CareerAgentBindingForStep(step *CareerAgentStepRecord) CareerAgentBinding {
	if step == nil {
		return CareerAgentBinding{}
	}
	b := CareerAgentBinding{CareerAnswerBinding: CareerAnswerBinding{IntentID: step.ID, RunID: step.ID, PayloadDigest: step.PayloadDigest, EvidenceDigest: step.EvidenceDigest, ProtocolDigest: step.ProtocolDigest, ModelDigest: step.ModelDigest}, SessionID: step.SessionID, SessionRevision: step.SessionRevision, Step: step.Number}
	if step.LeaseToken != nil {
		b.LeaseToken = *step.LeaseToken
	}
	if step.DeadlineAt != nil {
		b.DeadlineAt = *step.DeadlineAt
	}
	return b
}
