package types

import "time"

type CareerEvaluationRecord struct {
	ID                   string `gorm:"type:uuid;primaryKey"`
	TenantID             uint64
	SubjectID            string
	CurrentRevision      int64
	Linked               bool
	CreatedAt, UpdatedAt time.Time
}

func (CareerEvaluationRecord) TableName() string { return "career_evaluation_datasets" }

type CareerEvaluationSnapshotRecord struct {
	DatasetID string `gorm:"type:uuid;primaryKey"`
	Revision  int64  `gorm:"primaryKey"`
	TenantID  uint64
	SubjectID string
	Content   CareerEvaluationDatasetSnapshot `gorm:"serializer:json;type:jsonb"`
	ByteSize  int64
	CreatedAt time.Time
}

func (CareerEvaluationSnapshotRecord) TableName() string { return "career_evaluation_snapshots" }

type CareerEvaluationEvidenceRecord struct {
	DatasetID       string `gorm:"type:uuid;primaryKey"`
	EvidenceID      string `gorm:"type:uuid;primaryKey"`
	TenantID        uint64
	SubjectID       string
	Input           CareerEvaluationEvidenceInput `gorm:"serializer:json;type:jsonb"`
	Basis           CareerStructureBasis          `gorm:"serializer:json;type:jsonb"`
	DocumentID      *string                       `gorm:"type:uuid"`
	VersionID       *string                       `gorm:"type:uuid"`
	ExtractionRunID *string                       `gorm:"type:uuid"`
	ParserVersion   *string
	MemoryID        *string `gorm:"type:uuid"`
	MemoryRevision  *int64
	MemoryBasis     *CareerEvaluationMemoryBasis `gorm:"serializer:json;type:jsonb"`
	ByteSize        int64
}

func (CareerEvaluationEvidenceRecord) TableName() string { return "career_evaluation_evidence" }

type CareerEvaluationObservationRecord struct {
	ID              string `gorm:"type:uuid;primaryKey"`
	DatasetID       string `gorm:"type:uuid"`
	DatasetRevision int64
	TenantID        uint64
	SubjectID       string
	Content         CareerEvaluationObservation `gorm:"serializer:json;type:jsonb"`
	ContentHash     string
	ByteSize        int64
	CreatedAt       time.Time
}

func (CareerEvaluationObservationRecord) TableName() string { return "career_evaluation_observations" }

type CareerEvaluationReceipt struct {
	TenantID               uint64 `gorm:"primaryKey"`
	SubjectID              string `gorm:"primaryKey"`
	RequestKey             string `gorm:"primaryKey"`
	Operation, Fingerprint string
	DatasetID              *string `gorm:"type:uuid"`
	Revision               *int64
	ObservationID          *string `gorm:"type:uuid"`
	Deleted                bool
}

func (CareerEvaluationReceipt) TableName() string { return "career_evaluation_receipts" }
