package types

import "time"

// CareerMatchRecord keeps pins immutable. The flat keys provide composite SQL
// foreign-key enforcement; Basis is compared to the live pinned rows on use.
type CareerMatchRecord struct {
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

func (CareerMatchRecord) TableName() string { return "career_match_reports" }

// Content contains IDs and explicit reviewer decisions, never copied source or
// claim text. Fresh current-vs-pinned notices are not part of the stored record.
type CareerMatchSnapshot struct {
	ReportID  string `gorm:"type:uuid;primaryKey"`
	Revision  int    `gorm:"primaryKey"`
	TenantID  uint64
	SubjectID string             `gorm:"size:512"`
	Content   CareerMatchContent `gorm:"serializer:json;type:jsonb"`
	ByteSize  int64
	CreatedAt time.Time
}

func (CareerMatchSnapshot) TableName() string { return "career_match_snapshots" }

// Deletion keeps only the scoped opaque request-key hash. Fingerprint and report
// reference are cleared transactionally by the report's BEFORE DELETE trigger.
type CareerMatchReceipt struct {
	TenantID    uint64 `gorm:"primaryKey"`
	SubjectID   string `gorm:"size:512;primaryKey"`
	RequestKey  string `gorm:"size:64;primaryKey"`
	Fingerprint string
	ReportID    *string `gorm:"type:uuid"`
}

func (CareerMatchReceipt) TableName() string { return "career_match_receipts" }
