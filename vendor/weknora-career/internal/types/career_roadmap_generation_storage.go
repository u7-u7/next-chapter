package types

import "time"

// Internal persistence type; never serialize this record to HTTP.
type CareerRoadmapGenerationRecord struct {
	ID                                                     string `gorm:"type:uuid;primaryKey"`
	TenantID                                               uint64
	SubjectID                                              string
	RoadmapID                                              string `gorm:"type:uuid"`
	BaseRevision                                           int64
	ModelID, ModelDigest, Provider, ModelName, Destination string
	PayloadDigest, ProtocolDigest                          string
	Input                                                  CareerRoadmapGenerationInput     `gorm:"serializer:json;type:jsonb"`
	Messages                                               []CareerRoadmapGenerationMessage `gorm:"serializer:json;type:jsonb"`
	Proposal                                               *CareerRoadmapPlanContent        `gorm:"serializer:json;type:jsonb"`
	MembershipID                                           uint64
	MembershipUpdatedAt, UserUpdatedAt                     time.Time
	Status, SafeCode                                       string
	DeliveryWarning, DeliveryUnknown                       bool
	ExpiresAt                                              time.Time
	ConsumedAt, DeadlineAt                                 *time.Time
	CreatedAt, UpdatedAt                                   time.Time
}

func (CareerRoadmapGenerationRecord) TableName() string { return "career_roadmap_generations" }

type CareerRoadmapGenerationReceipt struct {
	TenantID   uint64  `gorm:"primaryKey"`
	SubjectID  string  `gorm:"primaryKey"`
	RequestKey string  `gorm:"primaryKey"`
	IntentID   string  `gorm:"type:uuid"`
	RunID      *string `gorm:"type:uuid"`
}

func (CareerRoadmapGenerationReceipt) TableName() string { return "career_roadmap_generation_receipts" }

type CareerRoadmapGenerationIssue struct {
	AdjustmentTaskIDs                                      []string
	RoadmapID                                              string
	ExpectedRevision                                       int64
	ModelID, ModelDigest, Provider, ModelName, Destination string
	Now                                                    time.Time
}
type CareerRoadmapGenerationConfirm struct {
	IntentID, RequestKey, ModelDigest string
	Now                               time.Time
	Timeout                           time.Duration
}

func (CareerRoadmapGenerationRecord) String() string { return "private roadmap generation [redacted]" }
func (CareerRoadmapGenerationRecord) GoString() string {
	return "private roadmap generation [redacted]"
}
func (CareerRoadmapGenerationRecord) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }
