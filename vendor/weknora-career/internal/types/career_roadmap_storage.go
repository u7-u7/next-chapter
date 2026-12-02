package types

import "time"

type CareerRoadmapRecord struct {
	ID                   string `gorm:"type:uuid;primaryKey"`
	TenantID             uint64
	SubjectID            string
	CurrentRevision      int64
	Basis                *CareerMatchBasis `gorm:"serializer:json;type:jsonb"`
	ResumeStructureID    *string           `gorm:"type:uuid"`
	ResumeRevision       *int
	JobStructureID       *string `gorm:"type:uuid"`
	JobRevision          *int
	CreatedAt, UpdatedAt time.Time
}

func (CareerRoadmapRecord) TableName() string { return "career_roadmaps" }

type CareerRoadmapSnapshotRecord struct {
	RoadmapID string `gorm:"type:uuid;primaryKey"`
	Revision  int64  `gorm:"primaryKey"`
	TenantID  uint64
	SubjectID string
	Operation string
	Content   CareerRoadmapSnapshot `gorm:"serializer:json;type:jsonb"`
	ByteSize  int64
	CreatedAt time.Time
}

func (CareerRoadmapSnapshotRecord) TableName() string { return "career_roadmap_snapshots" }

type CareerRoadmapEventRecord struct {
	ID        string `gorm:"type:uuid;primaryKey"`
	RoadmapID string `gorm:"type:uuid"`
	Revision  int64
	TenantID  uint64
	SubjectID string
	Kind      string
	Body      string `gorm:"type:jsonb"`
	ByteSize  int64
	CreatedAt time.Time
}

func (CareerRoadmapEventRecord) TableName() string { return "career_roadmap_events" }

type CareerRoadmapSourceLink struct {
	RoadmapID      string `gorm:"type:uuid;primaryKey"`
	RefHash        string `gorm:"primaryKey"`
	TenantID       uint64
	SubjectID      string
	Ref            CareerRoadmapSourceRef `gorm:"serializer:json;type:jsonb"`
	ReportID       *string                `gorm:"type:uuid"`
	ReportRevision *int
	RunID          *string `gorm:"type:uuid"`
	SessionID      *string `gorm:"type:uuid"`
}

func (CareerRoadmapSourceLink) TableName() string { return "career_roadmap_source_links" }

type CareerRoadmapReceipt struct {
	TenantID               uint64 `gorm:"primaryKey"`
	SubjectID              string `gorm:"primaryKey"`
	RequestKey             string `gorm:"primaryKey"`
	Operation, Fingerprint string
	RoadmapID              *string `gorm:"type:uuid"`
	Revision               *int64
	Deleted                bool
}

func (CareerRoadmapReceipt) TableName() string { return "career_roadmap_receipts" }
