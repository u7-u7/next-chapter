package types

import "time"

type CareerMemoryRecord struct {
	ID                   string `gorm:"type:uuid;primaryKey"`
	TenantID             uint64
	SubjectID            string
	CurrentRevision      int64
	CreatedAt, UpdatedAt time.Time
}

func (CareerMemoryRecord) TableName() string { return "career_memories" }

type CareerMemorySnapshotRecord struct {
	MemoryID  string `gorm:"type:uuid;primaryKey"`
	Revision  int64  `gorm:"primaryKey"`
	TenantID  uint64
	SubjectID string
	Operation string
	Content   CareerMemorySnapshot `gorm:"serializer:json;type:jsonb"`
	ByteSize  int64
	CreatedAt time.Time
}

func (CareerMemorySnapshotRecord) TableName() string { return "career_memory_snapshots" }

type CareerMemorySourceLink struct {
	MemoryID        string `gorm:"type:uuid;primaryKey"`
	RefHash         string `gorm:"primaryKey"`
	TenantID        uint64
	SubjectID       string
	Ref             CareerMemorySourceRef `gorm:"serializer:json;type:jsonb"`
	ReportID        *string               `gorm:"type:uuid"`
	ReportRevision  *int
	RunID           *string `gorm:"type:uuid"`
	SessionID       *string `gorm:"type:uuid"`
	RoadmapID       *string `gorm:"type:uuid"`
	RoadmapRevision *int64
}

func (CareerMemorySourceLink) TableName() string { return "career_memory_source_links" }

type CareerMemoryReceipt struct {
	TenantID               uint64 `gorm:"primaryKey"`
	SubjectID              string `gorm:"primaryKey"`
	RequestKey             string `gorm:"primaryKey"`
	Operation, Fingerprint string
	MemoryID               *string `gorm:"type:uuid"`
	Revision               *int64
	Deleted                bool
}

func (CareerMemoryReceipt) TableName() string { return "career_memory_receipts" }
