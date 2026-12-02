package types

import "time"

type CareerEvaluationRunRecord struct {
	ID                                  string `gorm:"type:uuid;primaryKey"`
	TenantID                            uint64
	SubjectID                           string
	DatasetID                           string `gorm:"type:uuid"`
	DatasetRevision                     int64
	Disclosure                          CareerEvaluationRunDisclosure `gorm:"serializer:json;type:jsonb"`
	PayloadDigest                       string
	MembershipID                        uint64
	MembershipUpdatedAt, UserUpdatedAt  time.Time
	Status, SafeCode, NativeStatus      string
	Native                              *CareerEvaluationNativeBatch `gorm:"serializer:json;type:jsonb"`
	CreatedAt, UpdatedAt, ExpiresAt     time.Time
	ConfirmedAt, DeadlineAt, LeaseUntil *time.Time
	LeaseToken                          *string `gorm:"type:uuid"`
}

func (CareerEvaluationRunRecord) TableName() string { return "career_evaluation_runs" }
func (CareerEvaluationRunRecord) String() string    { return "private live evaluation record [redacted]" }
func (CareerEvaluationRunRecord) GoString() string {
	return "private live evaluation record [redacted]"
}
func (CareerEvaluationRunRecord) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

type CareerEvaluationRunCaseRecord struct {
	ID                                       string `gorm:"type:uuid;primaryKey"`
	RunID                                    string `gorm:"type:uuid"`
	TenantID                                 uint64
	SubjectID                                string
	CaseID                                   string `gorm:"type:uuid"`
	Position                                 int
	ModelID, RequestDigest, Status, SafeCode string
	Hits                                     []CareerEvaluationRankedHit `gorm:"serializer:json;type:jsonb"`
	QueryElapsedMS                           *float64
	SendConsumedAt, DeadlineAt               *time.Time
	LeaseToken                               *string `gorm:"type:uuid"`
}

func (CareerEvaluationRunCaseRecord) TableName() string { return "career_evaluation_run_cases" }
func (CareerEvaluationRunCaseRecord) String() string {
	return "private live evaluation case [redacted]"
}
func (CareerEvaluationRunCaseRecord) GoString() string {
	return "private live evaluation case [redacted]"
}
