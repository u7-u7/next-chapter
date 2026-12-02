package types

import "time"

const (
	CareerInterviewIntentTTL             = 5 * time.Minute
	CareerInterviewRunTimeout            = 30 * time.Second
	CareerInterviewGenerationMaxIntents  = 1000
	CareerInterviewGenerationMaxRuns     = 2000
	CareerInterviewGenerationMaxAttempts = 5
)

// Trusted commands only. HTTP must never bind owner, digest, recipient or protocol.
type CareerInterviewIntentIssue struct {
	SelectedMemories                                                       []CareerInterviewMemorySelection
	SessionID, Operation                                                   string
	ExpectedRevision                                                       int64
	ModelID, ModelDigest, ProtocolDigest, Provider, ModelName, Destination string
	Now                                                                    time.Time
}
type CareerInterviewIntentConfirm struct {
	IntentID, RequestKey, CurrentModelDigest, CurrentProtocolDigest string
	Approved                                                        bool
	Now                                                             time.Time
}
type CareerInterviewIntentView struct {
	Disclosure      *CareerInterviewDisclosureSnapshot `json:"disclosure,omitempty"`
	ID              string                             `json:"id"`
	SessionID       string                             `json:"session_id"`
	ModelID         string                             `json:"model_id"`
	Provider        string                             `json:"provider"`
	ModelName       string                             `json:"model_name"`
	Destination     string                             `json:"destination"`
	ModelInput      CareerInterviewInput               `json:"model_input"`
	PreviousRunID   *string                            `json:"previous_run_id"`
	ParentRunID     *string                            `json:"parent_run_id"`
	DeliveryWarning bool                               `json:"delivery_warning"` // Includes unresolved delivery from ANY earlier run.
	CreatedAt       time.Time                          `json:"created_at"`
	ExpiresAt       time.Time                          `json:"expires_at"`
	Consumed        bool                               `json:"consumed"`
}

// No private source text or model credentials are persisted in intents/runs.
type CareerInterviewIntentRecord struct {
	ContextErasedAt                                                                       *time.Time `json:"-"`
	ID                                                                                    string     `gorm:"type:uuid;primaryKey"`
	TenantID                                                                              uint64
	SubjectID                                                                             string
	SessionID                                                                             string `gorm:"type:uuid"`
	SessionRevision                                                                       int64
	ExpectedNextSequence                                                                  int
	Operation                                                                             string
	ModelID, ModelDigest, ProtocolDigest, PayloadDigest, Provider, ModelName, Destination string
	Epoch                                                                                 int64
	PreviousRunID                                                                         *string `gorm:"type:uuid"`
	ParentRunID                                                                           *string `gorm:"type:uuid"`
	DeliveryWarning                                                                       bool
	Attempt                                                                               int
	MembershipID                                                                          uint64
	MembershipUpdatedAt, UserUpdatedAt                                                    time.Time
	CreatedAt, ExpiresAt                                                                  time.Time
	ConsumedAt                                                                            *time.Time
	RequestKey                                                                            *string
	RunID                                                                                 *string `gorm:"type:uuid"`
}

func (CareerInterviewIntentRecord) TableName() string { return "career_interview_generation_intents" }

type CareerInterviewGenerationSlot struct {
	TenantID           uint64 `gorm:"primaryKey"`
	SubjectID          string `gorm:"primaryKey"`
	SessionID          string `gorm:"type:uuid;primaryKey"`
	Epoch              int64
	HeadRunID          *string `gorm:"type:uuid"`
	UnresolvedDelivery bool
}

func (CareerInterviewGenerationSlot) TableName() string { return "career_interview_generation_slots" }

// Public run metadata; output is separately domain validated. Never returns raw model response.
type CareerInterviewRunRecord struct {
	ContextErasedAt         *time.Time `json:"-"`
	ID                      string     `json:"id" gorm:"type:uuid;primaryKey"`
	TenantID                uint64     `json:"-"`
	SubjectID               string     `json:"-"`
	IntentID                string     `json:"intent_id" gorm:"type:uuid"`
	SessionID               string     `json:"session_id" gorm:"type:uuid"`
	SessionRevision         int64      `json:"session_revision"`
	ExpectedNextSequence    int        `json:"expected_next_sequence"`
	Operation               string     `json:"operation"`
	Status                  string     `json:"status"`
	ErrorCode               string     `json:"error_code"`
	ModelID                 string     `json:"model_id"`
	ModelDigest             string     `json:"-"`
	ProtocolDigest          string     `json:"-"`
	PayloadDigest           string     `json:"-"`
	Epoch                   int64      `json:"-"`
	PreviousRunID           *string    `json:"previous_run_id" gorm:"type:uuid"`
	ParentRunID             *string    `json:"parent_run_id" gorm:"type:uuid"`
	DeliveryWarning         bool       `json:"delivery_warning"`
	Attempt                 int        `json:"attempt"`
	MembershipID            uint64     `json:"-"`
	MembershipUpdatedAt     time.Time  `json:"-"`
	UserUpdatedAt           time.Time  `json:"-"`
	CreatedAt               time.Time  `json:"created_at"`
	DeadlineAt              time.Time  `json:"deadline_at"`
	FinishedAt              *time.Time `json:"finished_at"`
	SendConsumedAt          *time.Time `json:"-"`
	DeliveryMayHaveOccurred bool       `json:"delivery_may_have_occurred" gorm:"-"`
	LeaseToken              string     `json:"-"`
}

func (CareerInterviewRunRecord) TableName() string { return "career_interview_generation_runs" }

type CareerInterviewGenerationReceipt struct {
	TenantID   uint64  `gorm:"primaryKey"`
	SubjectID  string  `gorm:"primaryKey"`
	RequestKey string  `gorm:"primaryKey"`
	IntentID   *string `gorm:"type:uuid"`
	RunID      *string `gorm:"type:uuid"`
	SessionID  *string `gorm:"type:uuid"`
}

func (CareerInterviewGenerationReceipt) TableName() string {
	return "career_interview_generation_receipts"
}

type CareerInterviewGenerationOutput struct {
	RunID           string                         `json:"run_id" gorm:"type:uuid;primaryKey"`
	TenantID        uint64                         `json:"-"`
	SubjectID       string                         `json:"-"`
	SessionID       string                         `json:"session_id" gorm:"type:uuid"`
	SessionRevision int64                          `json:"session_revision"`
	MessageID       *string                        `json:"message_id" gorm:"type:uuid"`
	Question        *CareerInterviewQuestionOutput `json:"question" gorm:"serializer:json;type:jsonb"`
	Review          *CareerInterviewReviewOutput   `json:"review" gorm:"serializer:json;type:jsonb"`
	CreatedAt       time.Time                      `json:"created_at"`
}

func (CareerInterviewGenerationOutput) TableName() string {
	return "career_interview_generation_outputs"
}

// Binding is internal worker state, never accepted from a user request.
type CareerInterviewSendBinding struct {
	IntentID, RunID, SessionID                                        string
	SessionRevision                                                   int64
	ExpectedNextSequence                                              int
	Operation, ModelDigest, ProtocolDigest, PayloadDigest, LeaseToken string
	DeadlineAt                                                        time.Time
}
type CareerInterviewGenerationLease struct {
	Run     CareerInterviewRunRecord
	Input   CareerInterviewInput
	Binding CareerInterviewSendBinding
}
type CareerInterviewGenerationComplete struct {
	Binding     CareerInterviewSendBinding
	RawOutput   []byte // Strictly reparsed against frozen server-rebuilt input.
	FailureCode string // allowlisted classification; never provider error text.
}
