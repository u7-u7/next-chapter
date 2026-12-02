package types

import (
	"encoding/json"
	"time"
)

const CareerGenerationIntentTTL = 5 * time.Minute
const CareerGenerationMaxOwnerIntents = 1000

// Internal trusted command, not an HTTP request. The service selects an enabled,
// allowlisted model and supplies a sanitized public destination; never credentials.
type CareerGenerationIntentIssue struct {
	CompositionID                                          string
	BoundaryRevision                                       int
	ModelID, ModelDigest, Provider, ModelName, Destination string
	ParentRunID                                            string
	Now                                                    time.Time
	Operation                                              string   `json:",omitempty"`
	RewriteTargetIDs                                       []string `json:",omitempty"`
	BaseApprovedID                                         *string  `json:",omitempty"`
	IncludeRewriteReason                                   bool     `json:",omitempty"`
}

// Confirm accepts only a server-issued intent and explicit approval. The model
// digest is freshly derived by the trusted service, never bound from HTTP JSON.
type CareerGenerationIntentConfirm struct {
	IntentID, RequestKey, CurrentModelDigest string
	Approved                                 bool
	Now                                      time.Time
}

// ExactPayload is reconstructed from immutable, owner-scoped sources. It is the
// actual selected model-input JSON, not a summary or assurance of anonymization.
type CareerGenerationIntentView struct {
	Operation                    string                    `json:"operation,omitempty"`
	RewriteTargetIDs             []string                  `json:"rewrite_target_ids,omitempty"`
	BaseApprovedID               *string                   `json:"base_approved_id,omitempty"`
	Messages                     []CareerGenerationMessage `json:"messages,omitempty"`
	RunID                        *string                   `json:"run_id,omitempty"`
	ID                           string                    `json:"id"`
	CompositionID                string                    `json:"composition_id"`
	BoundaryRevision             int                       `json:"boundary_revision"`
	ModelID                      string                    `json:"model_id"`
	Provider                     string                    `json:"provider"`
	ModelName                    string                    `json:"model_name"`
	Destination                  string                    `json:"destination"`
	ExactPayload                 json.RawMessage           `json:"exact_payload"`
	CreatedAt                    time.Time                 `json:"created_at"`
	ExpiresAt                    time.Time                 `json:"expires_at"`
	Consumed                     bool                      `json:"consumed"`
	ParentRunID                  *string                   `json:"parent_run_id"`
	PriorDeliveryMayHaveOccurred bool                      `json:"prior_delivery_may_have_occurred"`
	IncludeRewriteReason         bool                      `json:"include_rewrite_reason,omitempty"`
}

// Persistent bindings contain no source text, full Model object or credentials.
type CareerGenerationIntent struct {
	Operation                                                             string
	RewriteTargetIDs                                                      []string `gorm:"serializer:json;type:jsonb"`
	BaseApprovedID                                                        *string  `gorm:"type:uuid"`
	ProtocolDigest                                                        string
	ID                                                                    string `gorm:"type:uuid;primaryKey"`
	TenantID                                                              uint64
	SubjectID                                                             string
	CompositionID                                                         string `gorm:"type:uuid"`
	BoundaryRevision                                                      int
	ModelID, ModelDigest, PayloadDigest, Provider, ModelName, Destination string
	ParentRunID                                                           *string `gorm:"type:uuid"`
	PriorDeliveryMayHaveOccurred                                          bool
	MembershipID                                                          uint64
	MembershipUpdatedAt, UserUpdatedAt                                    time.Time
	CreatedAt, ExpiresAt                                                  time.Time
	ConsumedAt                                                            *time.Time
	RequestKey                                                            *string
	RunID                                                                 *string `gorm:"type:uuid"`
	ExpectedSlotEpoch                                                     *int64
	ExpectedHeadRunID                                                     *string `gorm:"type:uuid"`
	IncludeRewriteReason                                                  bool
}

func (CareerGenerationIntent) TableName() string { return "career_composition_generation_intents" }
