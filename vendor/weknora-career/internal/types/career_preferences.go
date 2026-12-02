package types

import (
	"errors"
	"time"
)

var ErrCareerPreferencesInvalid = errors.New("invalid private preferences")

const CareerDailyModelCallsMax = 10000

type CareerPreferenceFields struct {
	PreferredChatModelID   string `json:"preferred_chat_model_id"`
	AllowModelTransmission bool   `json:"allow_model_transmission"`
	AllowInterviewMemory   bool   `json:"allow_interview_memory"`
	DailyModelCallLimit    int    `json:"daily_model_call_limit"`
}
type CareerPreferences struct {
	TenantID               uint64 `json:"-" gorm:"primaryKey"`
	SubjectID              string `json:"-" gorm:"primaryKey"`
	Revision               int64  `json:"revision"`
	CareerPreferenceFields `gorm:"embedded"`
	CreatedAt              time.Time `json:"created_at"`
	UpdatedAt              time.Time `json:"updated_at"`
}

func (CareerPreferences) TableName() string { return "career_preferences" }

type CareerPreferenceWrite struct {
	CareerPreferenceFields
	ExpectedRevision int64 `json:"expected_revision"`
}
type CareerPreferenceUsage struct {
	UTCDate           string                  `json:"utc_date"`
	ReservedRequests  int                     `json:"reserved_requests"`
	RemainingRequests int                     `json:"remaining_requests"`
	Answers           *CareerDailyAnswerUsage `json:"answers,omitempty"`
}

type CareerDailyAnswerUsage struct {
	ReservedRequests int64                       `json:"reserved_requests"`
	ReportedRequests int64                       `json:"reported_requests"`
	ReportedFailures int64                       `json:"reported_failures"`
	PromptTokens     int64                       `json:"prompt_tokens"`
	CompletionTokens int64                       `json:"completion_tokens"`
	TotalTokens      int64                       `json:"total_tokens"`
	Estimates        []CareerDailyAnswerEstimate `json:"estimates"`
}

type CareerDailyAnswerEstimate struct {
	Currency    string `json:"currency"`
	AmountPicos string `json:"amount_picos"`
	Requests    int64  `json:"requests"`
}
type CareerPreferenceView struct {
	Preferences CareerPreferences     `json:"preferences"`
	Usage       CareerPreferenceUsage `json:"usage"`
}
type CareerPreferenceModelChoice struct {
	ID          string `json:"id"`
	Provider    string `json:"provider"`
	ModelName   string `json:"model_name"`
	Destination string `json:"destination"`
}
type CareerPreferencePage struct {
	CareerPreferenceView
	Models          []CareerPreferenceModelChoice `json:"models"`
	ModelsAvailable bool                          `json:"models_available"`
}
type CareerModelRequestReservation struct {
	TenantID                             uint64 `json:"-"`
	SubjectID, Operation, RunID, ModelID string `json:"-"`
	UsesMemory                           bool   `json:"-"`
	PreferencesRevision                  int64  `json:"-"`
	CredentialRevision                   int64  `json:"-"`
	UTCDate                              string `json:"-" gorm:"type:date"`
}

func (CareerModelRequestReservation) TableName() string { return "career_model_request_reservations" }
