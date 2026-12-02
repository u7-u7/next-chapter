package types

import (
	"errors"
	"time"
)

const (
	TypeCareerExtraction             = "career:private_extraction"
	CareerExtractionQueued           = "queued"
	CareerExtractionRunning          = "running"
	CareerExtractionSucceeded        = "succeeded"
	CareerExtractionFailed           = "failed"
	CareerExtractionCancelled        = "cancelled"
	CareerExtractionTimedOut         = "timed_out"
	CareerExtractionTimeout          = 30 * time.Second
	CareerExtractionQueueTimeout     = 5 * time.Minute
	CareerExtractionDispatchInterval = 15 * time.Second
	CareerExtractionMaxAttempts      = 5
	CareerExtractionMaxOwnerRuns     = 1000
	CareerExtractionMaxActive        = 2
	CareerExtractionMaxOutputBytes   = 100 * 1024 * 1024
)

type CareerExtractionError struct {
	Code        string `json:"code"`
	Retryable   bool   `json:"retryable"`
	SafeMessage string `json:"safe_message"`
}
type CareerExtractionEvent struct {
	State string    `json:"state"`
	At    time.Time `json:"at"`
	Code  *string   `json:"code"`
}
type CareerExtractionRun struct {
	ID                  string                  `json:"id" gorm:"type:uuid;primaryKey"`
	TenantID            uint64                  `json:"-"`
	SubjectID           string                  `json:"-" gorm:"size:512"`
	DocumentKind        string                  `json:"document_kind" gorm:"size:10;not null"`
	DocumentID          string                  `json:"document_id" gorm:"type:uuid"`
	VersionID           string                  `json:"version_id" gorm:"type:uuid"`
	SourceSHA256        string                  `json:"source_sha256"`
	ParserVersion       string                  `json:"parser_version"`
	Status              string                  `json:"status"`
	Attempt             int                     `json:"attempt"`
	ParentRunID         *string                 `json:"parent_run_id" gorm:"type:uuid"`
	CreatedAt           time.Time               `json:"created_at"`
	StartedAt           *time.Time              `json:"started_at"`
	FinishedAt          *time.Time              `json:"finished_at"`
	DeadlineAt          time.Time               `json:"deadline_at"`
	TimeoutSeconds      int                     `json:"timeout_seconds"`
	ErrorCode           string                  `json:"-"`
	Error               *CareerExtractionError  `json:"error" gorm:"-"`
	HasOutput           bool                    `json:"has_output"`
	Events              []CareerExtractionEvent `json:"events" gorm:"serializer:json;type:jsonb"`
	MembershipID        uint64                  `json:"-"`
	MembershipUpdatedAt time.Time               `json:"-"`
	UserUpdatedAt       time.Time               `json:"-"`
	LeaseToken          string                  `json:"-"`
	NextDispatchAt      time.Time               `json:"-"`
	EnqueueAttempts     int                     `json:"-"`
}

func (CareerExtractionRun) TableName() string { return "career_extraction_runs" }

type CareerExtractionBlock struct {
	Start   int           `json:"start"`
	End     int           `json:"end"`
	Locator SourceLocator `json:"locator"`
}
type CareerExtractionOutput struct {
	RunID        string                  `json:"-" gorm:"type:uuid;primaryKey"`
	TenantID     uint64                  `json:"-"`
	SubjectID    string                  `json:"-" gorm:"size:512"`
	Markdown     string                  `json:"markdown"`
	SourceBlocks []CareerExtractionBlock `json:"source_blocks" gorm:"serializer:json;type:jsonb"`
	Metadata     map[string]string       `json:"metadata" gorm:"serializer:json;type:jsonb"`
	ByteSize     int64                   `json:"-"`
}

func (CareerExtractionOutput) TableName() string { return "career_extraction_outputs" }

type CareerExtractionReceipt struct {
	TenantID    uint64 `gorm:"primaryKey"`
	SubjectID   string `gorm:"size:512;primaryKey"`
	RequestKey  string `gorm:"size:64;primaryKey"`
	Fingerprint string
	RunID       *string `gorm:"type:uuid"`
}

func (CareerExtractionReceipt) TableName() string { return "career_extraction_receipts" }

type CareerExtractionWrite struct {
	IdempotencyKey string `json:"idempotency_key"`
}

// Internal commands carry server-canonical identifiers, never a caller-chosen owner.
type CareerExtractionCreate struct {
	// Trusted kind, not accepted from a request/task payload. Legacy empty command
	// commands must be upgraded explicitly by the legacy entrypoint wrappers; no
	// missing-column or empty-kind persistence fallback is authorized.
	DocumentKind                                                               string
	DocumentID, VersionID, RequestKey, Fingerprint, ParserVersion, ParentRunID string
	Now                                                                        time.Time
}
type CareerExtractionLease struct {
	Run     *CareerExtractionRun
	Version *CareerDocumentVersion
	Content []byte
	Token   string
}

func CareerExtractionTerminal(status string) bool {
	return status == CareerExtractionSucceeded || status == CareerExtractionFailed || status == CareerExtractionCancelled || status == CareerExtractionTimedOut
}

// Readiness is checked without uploading source bytes or invoking a model.
type CareerExtractionCapabilities struct {
	Configured     bool    `json:"configured"`
	Ready          bool    `json:"ready"`
	ParserVersion  string  `json:"parser_version"`
	TimeoutSeconds int     `json:"timeout_seconds"`
	MaxAttempts    int     `json:"max_attempts"`
	MaxActiveRuns  int     `json:"max_active_runs"`
	Reason         *string `json:"reason"`
}

var ErrCareerExtractionLimit = errors.New("private extraction capacity limit reached")
