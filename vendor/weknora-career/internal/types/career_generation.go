package types

import (
	"errors"
	"time"
)

const (
	TypeCareerGeneration             = "career:private_composition_generation"
	CareerGenerationQueued           = "queued"
	CareerGenerationRunning          = "running"
	CareerGenerationSucceeded        = "succeeded"
	CareerGenerationFailed           = "failed"
	CareerGenerationCancelled        = "cancelled"
	CareerGenerationTimedOut         = "timed_out"
	CareerGenerationUnknown          = "unknown"
	CareerGenerationTimeout          = 30 * time.Second
	CareerGenerationQueueTimeout     = 5 * time.Minute
	CareerGenerationDispatchInterval = 15 * time.Second
	CareerGenerationMaxAttempts      = 5
	CareerGenerationMaxOwnerRuns     = 1000
	CareerGenerationMaxActive        = 2
	CareerGenerationMaxProposalBytes = 65536
	CareerGenerationMaxOwnerBytes    = 16 * 1024 * 1024
)

var ErrCareerGenerationInvalid = errors.New("invalid private generation request")
var ErrCareerGenerationLimit = errors.New("private generation capacity limit reached")

// Public state does not expose consent/config digests, credentials or lease tokens.
// DeliveryMayHaveOccurred remains true after send consumption, even on cancellation.
type CareerGenerationRun struct {
	Operation               string     `json:"operation,omitempty"`
	RewriteTargetIDs        []string   `json:"rewrite_target_ids,omitempty" gorm:"serializer:json;type:jsonb"`
	BaseApprovedID          *string    `json:"base_approved_id,omitempty" gorm:"type:uuid"`
	ProtocolDigest          string     `json:"-"`
	ID                      string     `json:"id" gorm:"type:uuid;primaryKey"`
	TenantID                uint64     `json:"-"`
	SubjectID               string     `json:"-"`
	CompositionID           string     `json:"composition_id" gorm:"type:uuid"`
	BoundaryRevision        int        `json:"boundary_revision"`
	ModelID                 string     `json:"model_id"`
	ModelDigest             string     `json:"-"`
	PayloadDigest           string     `json:"-"`
	ConsentDigest           string     `json:"-"`
	Status                  string     `json:"status"`
	Attempt                 int        `json:"attempt"`
	ParentRunID             *string    `json:"parent_run_id" gorm:"type:uuid"`
	CreatedAt               time.Time  `json:"created_at"`
	StartedAt               *time.Time `json:"started_at"`
	FinishedAt              *time.Time `json:"finished_at"`
	DeadlineAt              time.Time  `json:"deadline_at"`
	ConsentedAt             time.Time  `json:"consented_at"`
	SendConsumedAt          *time.Time `json:"-"`
	DeliveryMayHaveOccurred bool       `json:"delivery_may_have_occurred" gorm:"-"`
	ErrorCode               string     `json:"error_code"`
	HasProposal             bool       `json:"has_proposal"`
	MembershipID            uint64     `json:"-"`
	MembershipUpdatedAt     time.Time  `json:"-"`
	UserUpdatedAt           time.Time  `json:"-"`
	LeaseToken              string     `json:"-"`
	NextDispatchAt          time.Time  `json:"-"`
	Dispatches              int        `json:"-"`
	IncludeRewriteReason    bool       `json:"include_rewrite_reason,omitempty"`
}

func (CareerGenerationRun) TableName() string { return "career_composition_generations" }
func CareerGenerationTerminal(s string) bool {
	return s == CareerGenerationSucceeded || s == CareerGenerationFailed || s == CareerGenerationCancelled || s == CareerGenerationTimedOut || s == CareerGenerationUnknown
}

// Trusted internal command. HTTP must derive consent from a server-issued intent,
// not accept a caller-made digest or treat a boundary confirmation as consent.
type CareerGenerationCreate struct {
	CompositionID                                                  string
	BoundaryRevision                                               int
	ModelID, ModelDigest, PayloadDigest, ConsentDigest, RequestKey string
	ParentRunID                                                    string
	Now                                                            time.Time
	// Excluded from legacy receipt fingerprint JSON; enforce only for new sends.
	ExpectedSlotEpoch            *int64   `json:"-"`
	ExpectedHeadRunID            *string  `json:"-"`
	PriorDeliveryMayHaveOccurred bool     `json:"-"`
	Operation                    string   `json:",omitempty"`
	RewriteTargetIDs             []string `json:",omitempty"`
	BaseApprovedID               *string  `json:",omitempty"`
	ProtocolDigest               string   `json:",omitempty"`
	IncludeRewriteReason         bool     `json:",omitempty"`
}
type CareerGenerationLease struct {
	Run            *CareerGenerationRun
	Sources        *CareerMatchSources
	BoundaryReview *CareerCompositionBoundaryReview
	Token          string
	ResumeSource   *CareerStructureSource `json:"-"`
	BaseApproved   *CareerApprovedPreview `json:"-"`
}

// Only canonical ID suggestions can be stored; repository reparses against pins.
type CareerGenerationCompletion struct {
	RunID, LeaseToken, Status, SafeCode string
	ProposalJSON                        []byte
}
type CareerGenerationProposal struct {
	RunID            string    `json:"run_id" gorm:"type:uuid;primaryKey"`
	TenantID         uint64    `json:"-"`
	SubjectID        string    `json:"-"`
	CompositionID    string    `json:"composition_id" gorm:"type:uuid"`
	BoundaryRevision int       `json:"boundary_revision"`
	CanonicalJSON    []byte    `json:"-" gorm:"type:bytea"`
	ByteSize         int64     `json:"-"`
	CreatedAt        time.Time `json:"created_at"`
}

func (CareerGenerationProposal) TableName() string { return "career_composition_proposals" }

// ConsentDigest binds a random server-issued intent, not raw private content.
// It survives source/run deletion so a new HTTP key cannot replay old consent.
type CareerGenerationReceipt struct {
	TenantID      uint64 `gorm:"primaryKey"`
	SubjectID     string `gorm:"primaryKey"`
	RequestKey    string `gorm:"primaryKey"`
	Fingerprint   string
	ConsentDigest string
	RunID         *string `gorm:"type:uuid"`
}

func (CareerGenerationReceipt) TableName() string { return "career_composition_generation_receipts" }
