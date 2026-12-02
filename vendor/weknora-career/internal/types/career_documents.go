package types

import (
	"errors"
	"time"
)

const (
	CareerResume                     = "resume"
	CareerJob                        = "job"
	CareerMaxSourceBytes             = 10 * 1024 * 1024
	CareerMaxDocumentVersions        = 50
	CareerMaxDocuments               = 100
	CareerMaxStoredSourceBytes int64 = 200 * 1024 * 1024
)

// CareerDocument and its versions are private staging, never native KB resources.
// Owner fields are assigned only by the repository from the authenticated scope.
type CareerDocument struct {
	ID               string    `json:"id" gorm:"type:uuid;primaryKey"`
	TenantID         uint64    `json:"-" gorm:"index:career_documents_owner"`
	SubjectID        string    `json:"-" gorm:"size:512;index:career_documents_owner"`
	Kind             string    `json:"kind"`
	Title            string    `json:"title"`
	Company          string    `json:"company"`
	Location         string    `json:"location"`
	Revision         int64     `json:"revision"`
	CurrentVersionID string    `json:"current_version_id" gorm:"type:uuid"`
	VersionCount     int       `json:"version_count"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

func (CareerDocument) TableName() string { return "career_documents" }

type CareerDocumentVersion struct {
	ID               string    `json:"id" gorm:"type:uuid;primaryKey"`
	DocumentID       string    `json:"document_id" gorm:"type:uuid;index"`
	TenantID         uint64    `json:"-"`
	SubjectID        string    `json:"-" gorm:"size:512"`
	VersionNumber    int       `json:"version_number"`
	Title            string    `json:"title"`
	Company          string    `json:"company"`
	Location         string    `json:"location"`
	SourceKind       string    `json:"source_kind"`
	FileName         string    `json:"file_name"`
	MediaType        string    `json:"media_type"`
	ByteSize         int64     `json:"byte_size"`
	SHA256           string    `json:"sha256"`
	ExtractionStatus string    `json:"extraction_status"`
	ParserID         *string   `json:"parser_id"`
	ExtractedText    *string   `json:"extracted_text"`
	ErrorCode        *string   `json:"error_code"`
	CreatedAt        time.Time `json:"created_at"`
}

func (CareerDocumentVersion) TableName() string { return "career_document_versions" }

// Blob is deliberately separate so metadata listing cannot fetch/serialize bytes.
type CareerSourceBlob struct {
	VersionID  string `json:"-" gorm:"type:uuid;primaryKey"`
	DocumentID string `json:"-" gorm:"type:uuid;index"`
	TenantID   uint64 `json:"-"`
	SubjectID  string `json:"-" gorm:"size:512"`
	Content    []byte `json:"-" gorm:"type:bytea"`
}

func (CareerSourceBlob) TableName() string { return "career_source_blobs" }

// Deletion clears receipt document/version references and the request fingerprint.
// Only the scoped opaque request-key hash and tombstone remain, preventing a
// retried upload from silently resurrecting deleted private source bytes.
type CareerDocumentReceipt struct {
	TenantID    uint64 `gorm:"primaryKey"`
	SubjectID   string `gorm:"size:512;primaryKey"`
	RequestKey  string `gorm:"size:64;primaryKey"`
	Fingerprint string
	DocumentID  *string `gorm:"type:uuid"`
	VersionID   *string `gorm:"type:uuid"`
	Deleted     bool
	CreatedAt   time.Time
}

func (CareerDocumentReceipt) TableName() string { return "career_document_receipts" }

type CareerDocumentDetail struct {
	Document *CareerDocument          `json:"document"`
	Versions []*CareerDocumentVersion `json:"versions"`
}
type CareerDocumentMutation struct {
	Document *CareerDocument        `json:"document"`
	Version  *CareerDocumentVersion `json:"version"`
	Replayed bool                   `json:"replayed"`
}

// CareerSourceWrite is an internal validated command, NOT bound from HTTP JSON.
type CareerSourceWrite struct {
	Kind, DocumentID, Title, Company, Location                       string
	FileName, MediaType, SourceKind, RequestKey, Fingerprint, SHA256 string
	ExpectedRevision                                                 int64
	Content                                                          []byte
}
type CareerJobWrite struct {
	Title            string `json:"title"`
	Company          string `json:"company"`
	Location         string `json:"location"`
	Text             string `json:"text"`
	IdempotencyKey   string `json:"idempotency_key"`
	ExpectedRevision *int64 `json:"expected_revision,omitempty"`
}
type CareerResumeUpload struct {
	Title, FileName, IdempotencyKey string
	ExpectedRevision                int64
	Content                         []byte
}

// CareerJobFileUpload is populated only by the strict multipart handler, never
// bound from arbitrary JSON. Kind/source provenance are server-derived.
type CareerJobFileUpload struct {
	Title, Company, Location, FileName, IdempotencyKey string
	ExpectedRevision                                   int64
	Content                                            []byte
}

var ErrCareerSourceLimit = errors.New("private source limit reached: at most 100 documents, 50 versions per document and 200 MiB stored bytes")

// One row is locked for each owner, serializing quota-sensitive writes/deletions.
type CareerSourceQuota struct {
	TenantID  uint64 `gorm:"primaryKey"`
	SubjectID string `gorm:"size:512;primaryKey"`
}

func (CareerSourceQuota) TableName() string { return "career_source_quotas" }
