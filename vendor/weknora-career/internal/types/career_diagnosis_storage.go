package types

import "time"

// Internal records are never serialized as an HTTP response.
type CareerDiagnosisRecord struct {
	ID                  string `gorm:"type:uuid;primaryKey"`
	TenantID            uint64
	SubjectID           string
	DocumentID          string  `gorm:"type:uuid"`
	VersionID           string  `gorm:"type:uuid"`
	ExtractionRunID     string  `gorm:"type:uuid"`
	StructureID         *string `gorm:"type:uuid"`
	StructureRevision   *int
	Basis               CareerStructureBasis  `gorm:"serializer:json;type:jsonb"`
	Model               CareerDiagnosisChoice `gorm:"serializer:json;type:jsonb"`
	ModelID             string
	ModelDigest         string
	Plan                CareerDiagnosisPlan `gorm:"serializer:json;type:jsonb"`
	Status              string
	Summary             string
	ReviewRevision      int
	CreatedAt           time.Time
	ExpiresAt           time.Time
	UpdatedAt           time.Time
	MembershipID        uint64
	MembershipUpdatedAt time.Time
	UserUpdatedAt       time.Time
}

func (CareerDiagnosisRecord) TableName() string { return "career_diagnosis_reports" }

type CareerDiagnosisCallRecord struct {
	ID               string `gorm:"type:uuid;primaryKey"`
	ReportID         string `gorm:"type:uuid"`
	TenantID         uint64
	SubjectID        string
	ModelID          string
	Position         int
	Kind             string
	Channel          string
	Core             *CareerDiagnosisRange `gorm:"serializer:json;type:jsonb"`
	Children         []string              `gorm:"serializer:json;type:jsonb"`
	Status           string
	SafeCode         string
	Input            *CareerDiagnosisInput `gorm:"serializer:json;type:jsonb"`
	InputDigest      string
	ProtocolDigest   string
	Result           *CareerDiagnosisResult `gorm:"serializer:json;type:jsonb"`
	ByteSize         int64
	CreatedAt        time.Time
	UpdatedAt        time.Time
	FinishedAt       *time.Time
	ConfirmedAt      *time.Time
	ConsentExpiresAt *time.Time
	SendConsumedAt   *time.Time
	LeaseToken       *string `gorm:"type:uuid"`
	DeadlineAt       *time.Time
}

func (CareerDiagnosisCallRecord) TableName() string { return "career_diagnosis_calls" }

type CareerDiagnosisIntentRecord struct {
	ID             string `gorm:"type:uuid;primaryKey"`
	CallID         string `gorm:"type:uuid"`
	ReportID       string `gorm:"type:uuid"`
	TenantID       uint64
	SubjectID      string
	ModelDigest    string
	InputDigest    string
	ProtocolDigest string
	CreatedAt      time.Time
	ExpiresAt      time.Time
	ConsumedAt     *time.Time
	RequestKey     *string
}

func (CareerDiagnosisIntentRecord) TableName() string { return "career_diagnosis_intents" }

type CareerDiagnosisReceipt struct {
	TenantID    uint64 `gorm:"primaryKey"`
	SubjectID   string `gorm:"primaryKey"`
	RequestKey  string `gorm:"primaryKey"`
	Fingerprint string
	ReportID    *string `gorm:"type:uuid"`
}

func (CareerDiagnosisReceipt) TableName() string { return "career_diagnosis_receipts" }

type CareerDiagnosisReviewRecord struct {
	ReportID  string `gorm:"type:uuid;primaryKey"`
	Revision  int    `gorm:"primaryKey"`
	TenantID  uint64
	SubjectID string
	Decisions []CareerDiagnosisDecision `gorm:"serializer:json;type:jsonb"`
	CreatedAt time.Time
}

func (CareerDiagnosisReviewRecord) TableName() string { return "career_diagnosis_review_snapshots" }

type CareerDiagnosisCreate struct {
	DocumentID, VersionID, ExtractionRunID string
	Review                                 *CareerResumeDiagnosisReviewPin
	Model                                  CareerDiagnosisChoice
	ModelDigest, RequestKey                string
	Plan                                   CareerDiagnosisPlan
}
type CareerDiagnosisLease struct {
	Report *CareerDiagnosisRecord
	Call   *CareerDiagnosisCallRecord
	Source *CareerDiagnosisSource
	Token  string
}
