package types

import (
	"errors"
	"time"
)

const (
	CareerInterviewMaxSessions = 500
	CareerInterviewMaxReceipts = 10000
)

var ErrCareerInterviewInvalid = errors.New("invalid private interview session")
var ErrCareerInterviewLimit = errors.New("private interview capacity exceeded")

// Trusted storage commands: service derives hashes, repository derives all pins.
type CareerInterviewCreate struct {
	Mode              string
	ResumeStructureID string
	ResumeRevision    int
	JobStructureID    string
	JobRevision       int
	RequestKey        string
}
type CareerInterviewAnswer struct {
	ExpectedRevision int64
	QuestionID       string
	QuestionSequence int
	Text             string
	Skipped          bool
	RequestKey       string
}
type CareerInterviewView struct {
	Session  CareerInterviewSession   `json:"session"`
	Messages []CareerInterviewMessage `json:"messages"`
}
type CareerInterviewAnswerResult struct {
	Session CareerInterviewSession `json:"session"`
	Message CareerInterviewMessage `json:"message"`
}

// Server-only rehydration. Exact raw text, not manually corrected claim values.
type CareerInterviewPreparedSources struct {
	Session    CareerInterviewSession   `json:"-"`
	Sources    []CareerInterviewSource  `json:"-"`
	Transcript []CareerInterviewMessage `json:"-"`
}
type CareerInterviewRecord struct {
	ID                string `gorm:"type:uuid;primaryKey"`
	TenantID          uint64
	SubjectID         string
	Mode              string
	Revision          int64
	Status            string
	Basis             CareerMatchBasis `gorm:"serializer:json;type:jsonb"`
	ResumeStructureID string           `gorm:"type:uuid"`
	ResumeRevision    int
	JobStructureID    string `gorm:"type:uuid"`
	JobRevision       int
	NextSequence      int
	CreatedAt         time.Time
	UpdatedAt         time.Time
	EndedAt           *time.Time
}

func (CareerInterviewRecord) TableName() string { return "career_interview_sessions" }

type CareerInterviewMessageRecord struct {
	ID        string `gorm:"type:uuid;primaryKey"`
	TenantID  uint64
	SubjectID string
	SessionID string `gorm:"type:uuid"`
	Sequence  int
	Role      string
	Kind      string
	Text      string
	CreatedAt time.Time
}

func (CareerInterviewMessageRecord) TableName() string { return "career_interview_messages" }

type CareerInterviewReceipt struct {
	TenantID    uint64 `gorm:"primaryKey"`
	SubjectID   string `gorm:"primaryKey"`
	RequestKey  string `gorm:"primaryKey"`
	Operation   string
	Fingerprint string
	SessionID   *string `gorm:"type:uuid"`
	MessageID   *string `gorm:"type:uuid"`
}

func (CareerInterviewReceipt) TableName() string { return "career_interview_receipts" }
