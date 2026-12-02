package types

import (
	"encoding/json"
	"math"
	"strconv"
	"time"
)

type CareerAnswerIssue struct {
	Question   string                           `json:"question"`
	ModelID    string                           `json:"model_id"`
	Mode       string                           `json:"mode"`
	QueryID    string                           `json:"query_id"`
	Selections []CareerKnowledgeSearchSelection `json:"selections"`
}
type CareerAnswerCapabilities struct {
	Available bool                          `json:"available"`
	Reason    string                        `json:"reason"`
	Models    []CareerPreferenceModelChoice `json:"models"`
}

// Server-only input. HTTP cannot provide retrieval hits, provenance or digests.
type CareerAnswerPrepare struct {
	Question, Mode, ModelID, ModelDigest, CredentialBinding, Provider, ModelName, Destination string
	QueryID                                                                                   *string
	Hits                                                                                      []CareerNativeIndexHit
	RateQuote                                                                                 *CareerAnswerUnitRate
}
type CareerAnswerBinding struct {
	IntentID, RunID, LeaseToken                                string
	PayloadDigest, EvidenceDigest, ProtocolDigest, ModelDigest string
	DeadlineAt                                                 time.Time
}
type CareerAnswerRecord struct {
	ID                                                                        string `gorm:"type:uuid;primaryKey"`
	TenantID                                                                  uint64
	SubjectID, Question, RetrievalMode                                        string
	RetrievalQueryID                                                          *string `gorm:"type:uuid"`
	EvidenceJSON                                                              []byte  `gorm:"column:evidence_json;type:bytea"`
	MessagesJSON                                                              []byte  `gorm:"column:messages_json;type:bytea"`
	SourceCount                                                               int
	ModelID, ModelDigest, CredentialBinding, Provider, ModelName, Destination string
	CredentialRevision                                                        int64
	PayloadDigest, EvidenceDigest, ProtocolDigest, Status, ErrorCode          string
	CreatedAt, ExpiresAt                                                      time.Time
	SendConsumedAt, DeadlineAt, CompletedAt                                   *time.Time
	LeaseToken                                                                *string `gorm:"type:uuid"`
	RequestKey                                                                *string
	OutputJSON                                                                []byte `gorm:"column:output_json;type:bytea"`
}

func (CareerAnswerRecord) TableName() string            { return "career_answers" }
func (CareerAnswerRecord) String() string               { return "private answer record [redacted]" }
func (CareerAnswerRecord) GoString() string             { return "private answer record [redacted]" }
func (CareerAnswerRecord) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

type CareerAnswerSource struct {
	AnswerID   string `gorm:"type:uuid;primaryKey"`
	PolicyID   string `gorm:"type:uuid;primaryKey"`
	TenantID   uint64
	SubjectID  string
	Generation int64
}

func (CareerAnswerSource) TableName() string { return "career_answer_sources" }

type CareerAnswerReceipt struct {
	TenantID   uint64  `gorm:"primaryKey"`
	SubjectID  string  `gorm:"primaryKey"`
	RequestKey string  `gorm:"primaryKey"`
	AnswerID   *string `gorm:"type:uuid"`
}

func (CareerAnswerReceipt) TableName() string { return "career_answer_receipts" }

type CareerAnswerWireMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// CareerAnswerTokenCounts is a comparable, provider-reported accounting fact.
// A nil value means reliable counts were unavailable for the saved answer.
type CareerAnswerTokenCounts struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

func (c CareerAnswerTokenCounts) Valid() bool {
	return c.PromptTokens > 0 && c.CompletionTokens > 0 &&
		c.TotalTokens > 0 && c.TotalTokens <= math.MaxInt32 &&
		c.PromptTokens < c.TotalTokens && c.CompletionTokens == c.TotalTokens-c.PromptTokens
}

// The rates are millionths of one currency unit per million tokens. The
// resulting pico-unit integer is serialized as text to retain all digits.
type CareerAnswerUnitRate struct {
	Currency                   string `json:"currency"`
	PromptMicrosPerMillion     int64  `json:"prompt_micros_per_million"`
	CompletionMicrosPerMillion int64  `json:"completion_micros_per_million"`
}

func (r CareerAnswerUnitRate) Valid() bool {
	if len(r.Currency) != 3 || r.PromptMicrosPerMillion < 0 || r.PromptMicrosPerMillion > 1_000_000_000 ||
		r.CompletionMicrosPerMillion < 0 || r.CompletionMicrosPerMillion > 1_000_000_000 {
		return false
	}
	for _, c := range r.Currency {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return true
}

type CareerAnswerCostEstimate struct {
	Rate        CareerAnswerUnitRate `json:"rate"`
	AmountPicos string               `json:"amount_picos"`
}

func (r *CareerAnswerUnitRate) Estimate(c *CareerAnswerTokenCounts) *CareerAnswerCostEstimate {
	if r == nil || !r.Valid() || c == nil || !c.Valid() {
		return nil
	}
	total := int64(c.PromptTokens)*r.PromptMicrosPerMillion + int64(c.CompletionTokens)*r.CompletionMicrosPerMillion
	return &CareerAnswerCostEstimate{Rate: *r, AmountPicos: strconv.FormatInt(total, 10)}
}

type CareerAnswerView struct {
	ID                      string                        `json:"id"`
	Question                string                        `json:"question"`
	Mode                    string                        `json:"mode"`
	QueryID                 *string                       `json:"query_id"`
	ModelID                 string                        `json:"model_id"`
	Provider                string                        `json:"provider"`
	ModelName               string                        `json:"model_name"`
	Destination             string                        `json:"destination"`
	Messages                []CareerAnswerWireMessage     `json:"messages"`
	Evidence                []CareerNativeIndexHit        `json:"evidence"`
	Status                  string                        `json:"status"`
	ErrorCode               string                        `json:"error_code"`
	DeliveryMayHaveOccurred bool                          `json:"delivery_may_have_occurred"`
	CreatedAt               time.Time                     `json:"created_at"`
	ExpiresAt               time.Time                     `json:"expires_at"`
	Output                  json.RawMessage               `json:"output"`
	TokenUsage              *CareerAnswerTokenCounts      `json:"token_usage,omitempty"`
	RateQuote               *CareerAnswerUnitRate         `json:"rate_quote,omitempty"`
	EstimatedCost           *CareerAnswerCostEstimate     `json:"estimated_cost,omitempty"`
	MemoryEvidence          []CareerAnswerMemoryCandidate `json:"memory_evidence,omitempty"`
	// Each subquote's locators are rebuilt from the original; whole-hit locators
	// must never be displayed as if they locate a smaller quote exactly.
	Citations []CareerNativeIndexHit `json:"citations"`
}

func (CareerAnswerView) String() string   { return "private answer view [redacted]" }
func (CareerAnswerView) GoString() string { return "private answer view [redacted]" }

type CareerAnswerDispatch struct {
	View     *CareerAnswerView
	Binding  CareerAnswerBinding
	Replayed bool
}

func (CareerAnswerDispatch) String() string               { return "private answer dispatch [redacted]" }
func (CareerAnswerDispatch) GoString() string             { return "private answer dispatch [redacted]" }
func (CareerAnswerDispatch) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }
func (CareerAnswerPrepare) String() string                { return "private answer preparation [redacted]" }
func (CareerAnswerPrepare) GoString() string              { return "private answer preparation [redacted]" }
func (CareerAnswerPrepare) MarshalJSON() ([]byte, error)  { return []byte("{}"), nil }
