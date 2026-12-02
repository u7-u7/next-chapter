package types

import "time"

// These are internal server records/commands, never public ownership or consent
// DTOs. Private bytes, nonce, lease and credential fingerprints are redacted.
type CareerAgentSessionRecord struct {
	ID                                   string `gorm:"type:uuid;primaryKey"`
	TenantID                             uint64
	SubjectID, Question, ModelID, Status string
	SourceCount                          int
	Revision                             int64
	HeadStepID                           *string `gorm:"type:uuid"`
	BaseStateJSON, StateJSON             []byte  `gorm:"type:bytea"`
	CreatedAt, UpdatedAt                 time.Time
}

func (CareerAgentSessionRecord) TableName() string            { return "career_agent_sessions" }
func (CareerAgentSessionRecord) String() string               { return "private research session [redacted]" }
func (CareerAgentSessionRecord) GoString() string             { return "private research session [redacted]" }
func (CareerAgentSessionRecord) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

type CareerAgentStepRecord struct {
	ID                                                                        string `gorm:"type:uuid;primaryKey"`
	SessionID                                                                 string `gorm:"type:uuid"`
	TenantID                                                                  uint64
	SubjectID                                                                 string
	SessionRevision                                                           int64
	Number                                                                    int
	SnapshotJSON, MessagesJSON                                                []byte `gorm:"type:bytea"`
	ModelID, ModelDigest, CredentialBinding, Provider, ModelName, Destination string
	CredentialRevision                                                        int64
	PayloadDigest, EvidenceDigest, ProtocolDigest, Status, ErrorCode          string
	CreatedAt, ExpiresAt                                                      time.Time
	SendConsumedAt, DeadlineAt, CompletedAt                                   *time.Time
	LeaseToken                                                                *string `gorm:"type:uuid"`
	RequestKey                                                                *string
	OutputJSON, ObservedJSON                                                  []byte `gorm:"type:bytea"`
	Outcome                                                                   string
}

func (CareerAgentStepRecord) TableName() string            { return "career_agent_steps" }
func (CareerAgentStepRecord) String() string               { return "private research step [redacted]" }
func (CareerAgentStepRecord) GoString() string             { return "private research step [redacted]" }
func (CareerAgentStepRecord) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

type CareerAgentSessionSource struct {
	SessionID  string `gorm:"type:uuid;primaryKey"`
	PolicyID   string `gorm:"type:uuid;primaryKey"`
	TenantID   uint64
	SubjectID  string
	Generation int64
}

func (CareerAgentSessionSource) TableName() string { return "career_agent_sources" }

type CareerAgentStepReceipt struct {
	TenantID   uint64  `gorm:"primaryKey"`
	SubjectID  string  `gorm:"primaryKey"`
	RequestKey string  `gorm:"primaryKey"`
	StepID     *string `gorm:"type:uuid"`
}

func (CareerAgentStepReceipt) TableName() string { return "career_agent_receipts" }

type CareerAgentCreate struct {
	Question, ModelID string
	Selections        []CareerKnowledgeSearchSelection
	QueryIDs          []string
}
type CareerAgentStepPrepare struct {
	ModelID, ModelDigest, CredentialBinding, Provider, ModelName, Destination string
}
type CareerAgentBundle struct {
	Session *CareerAgentSessionRecord
	Steps   []CareerAgentStepRecord
	// Ordered final subquotes are freshly rebuilt from the current original.
	Citations []CareerNativeIndexHit
}

func (CareerAgentBundle) String() string               { return "private research bundle [redacted]" }
func (CareerAgentBundle) GoString() string             { return "private research bundle [redacted]" }
func (CareerAgentBundle) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

type CareerAgentDispatch struct {
	Step     *CareerAgentStepRecord
	Binding  CareerAgentBinding
	Replayed bool
}

func (CareerAgentDispatch) String() string               { return "private research dispatch [redacted]" }
func (CareerAgentDispatch) GoString() string             { return "private research dispatch [redacted]" }
func (CareerAgentDispatch) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }
