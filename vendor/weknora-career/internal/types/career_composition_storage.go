package types

import "time"

type CareerCompositionRecord struct {
	ID                string `gorm:"type:uuid;primaryKey"`
	TenantID          uint64
	SubjectID         string `gorm:"size:512"`
	ResumeStructureID string `gorm:"type:uuid"`
	ResumeRevision    int
	JobStructureID    string `gorm:"type:uuid"`
	JobRevision       int
	Basis             CareerMatchBasis `gorm:"serializer:json;type:jsonb"`
	CurrentRevision   int
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func (CareerCompositionRecord) TableName() string { return "career_compositions" }

// This foundation has no AI proposal write ingress. Generation requires a later
// separately authorized, fenced persistent attempt and a successful result FK.
type CareerCompositionSnapshot struct {
	BoundaryReview *CareerCompositionBoundaryReview `gorm:"serializer:json;type:jsonb"`
	CompositionID  string                           `gorm:"type:uuid;primaryKey"`
	Revision       int                              `gorm:"primaryKey"`
	TenantID       uint64
	SubjectID      string
	Stage          string
	GroupOrder     []string `gorm:"serializer:json;type:jsonb"`
	ByteSize       int64
	CreatedAt      time.Time
}

func (CareerCompositionSnapshot) TableName() string { return "career_composition_snapshots" }

type CareerCompositionReceipt struct {
	TenantID      uint64 `gorm:"primaryKey"`
	SubjectID     string `gorm:"size:512;primaryKey"`
	RequestKey    string `gorm:"size:64;primaryKey"`
	Fingerprint   string
	CompositionID *string `gorm:"type:uuid"`
}

func (CareerCompositionReceipt) TableName() string { return "career_composition_receipts" }
