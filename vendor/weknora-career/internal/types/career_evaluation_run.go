package types

import (
	"errors"
	"time"
)

const CareerEvaluationRunProtocolV1 = "career-evaluation-live/v1"
const CareerEvaluationRunProtocol = CareerEvaluationRunProtocolV1
const CareerEvaluationNativeAlgorithm = "memory-manifest-bm25-v1"
const CareerEvaluationNativeEngine = "pg_search/0.25.11"

var ErrCareerEvaluationRunUnavailable = errors.New("private live evaluation unavailable")

type CareerEvaluationRunIssueWrite struct {
	DatasetRevision int64    `json:"dataset_revision"`
	Purpose         string   `json:"purpose"`
	K               int      `json:"k"`
	ProjectionIDs   []string `json:"projection_ids"`
}
type CareerEvaluationRunConfirmWrite struct {
	ApproveConfirmed bool   `json:"approve_confirmed"`
	IdempotencyKey   string `json:"idempotency_key"`
}
type CareerEvaluationRunCapabilities struct {
	Available           bool   `json:"available"`
	Reason              string `json:"reason"`
	Destination         string `json:"destination"`
	NativeAlgorithm     string `json:"native_algorithm"`
	NativeEngineVersion string `json:"native_engine_version"`
}
type CareerEvaluationRunManifest struct {
	EvidenceID     string    `json:"evidence_id"`
	MemoryID       string    `json:"memory_id"`
	Revision       int64     `json:"revision"`
	ContentSHA256  string    `json:"content_sha256"`
	ProjectionID   string    `json:"projection_id"`
	UseUntil       time.Time `json:"use_until"`
	NativeUseUntil time.Time `json:"native_use_until"`
}

// The field order matches the existing client's canonical JSON map encoding.
// Authentication is operator managed and deliberately absent from disclosure.
type CareerEvaluationOVFindBody struct {
	ContextType string   `json:"context_type"`
	Level       int      `json:"level"`
	Limit       int      `json:"limit"`
	Query       string   `json:"query"`
	ReadContent bool     `json:"read_content"`
	Tags        []string `json:"tags"`
	TargetURI   []string `json:"target_uri"`
}
type CareerEvaluationOVRequest struct {
	Method  string                     `json:"method"`
	Path    string                     `json:"path"`
	Account string                     `json:"account"`
	User    string                     `json:"user"`
	Role    string                     `json:"role"`
	Body    CareerEvaluationOVFindBody `json:"body"`
}
type CareerEvaluationRunQuery struct {
	CaseID  string                    `json:"case_id"`
	Query   string                    `json:"query"`
	Request CareerEvaluationOVRequest `json:"request"`
}
type CareerEvaluationRunDisclosure struct {
	ProtocolVersion     string                        `json:"protocol_version"`
	DatasetID           string                        `json:"dataset_id"`
	DatasetRevision     int64                         `json:"dataset_revision"`
	Purpose             string                        `json:"purpose"`
	K                   int                           `json:"k"`
	NativeAlgorithm     string                        `json:"native_algorithm"`
	NativeEngineVersion string                        `json:"native_engine_version"`
	Destination         string                        `json:"destination"`
	RecipientDigest     string                        `json:"recipient_digest"`
	Manifest            []CareerEvaluationRunManifest `json:"manifest"`
	Cases               []CareerEvaluationRunQuery    `json:"cases"`
}
type CareerEvaluationRunCase struct {
	CaseID                  string                      `json:"case_id"`
	Status                  string                      `json:"status"`
	SafeCode                string                      `json:"safe_code"`
	DeliveryMayHaveOccurred bool                        `json:"delivery_may_have_occurred"`
	Hits                    []CareerEvaluationRankedHit `json:"hits"`
	QueryElapsedMS          *float64                    `json:"query_elapsed_ms"`
}
type CareerEvaluationRunArm struct {
	Provenance    string                  `json:"provenance"`
	EngineVersion string                  `json:"engine_version"`
	Algorithm     string                  `json:"algorithm"`
	IndexBuildMS  *float64                `json:"index_build_ms"`
	Metrics       *CareerEvaluationReport `json:"metrics"`
}
type CareerEvaluationRun struct {
	ID               string                        `json:"id"`
	DatasetID        string                        `json:"dataset_id"`
	DatasetRevision  int64                         `json:"dataset_revision"`
	Status           string                        `json:"status"`
	SafeCode         string                        `json:"safe_code"`
	Disclosure       CareerEvaluationRunDisclosure `json:"disclosure"`
	PayloadDigest    string                        `json:"payload_digest"`
	ExpiresAt        time.Time                     `json:"expires_at"`
	DeadlineAt       *time.Time                    `json:"deadline_at"`
	ConfirmedAt      *time.Time                    `json:"confirmed_at"`
	CreatedAt        time.Time                     `json:"created_at"`
	UpdatedAt        time.Time                     `json:"updated_at"`
	NativeStatus     string                        `json:"native_status"`
	Native           *CareerEvaluationNativeBatch  `json:"native"`
	Cases            []CareerEvaluationRunCase     `json:"cases"`
	NativeReport     *CareerEvaluationRunArm       `json:"native_report"`
	OpenVikingReport *CareerEvaluationRunArm       `json:"openviking_report"`
}

func (CareerEvaluationRun) String() string   { return "private live evaluation [redacted]" }
func (CareerEvaluationRun) GoString() string { return "private live evaluation [redacted]" }

// Trusted worker records and dispatches are not browser-supplied capabilities.
type CareerEvaluationRunIssue struct {
	DatasetID string
	CareerEvaluationRunIssueWrite
	RecipientDigest, Destination string
}
type CareerEvaluationRunConfirm struct {
	ID, RequestKey, RecipientDigest string
}
type CareerEvaluationRunLease struct{ ID, Token string }
type CareerEvaluationRunDispatch struct {
	RunID, CaseID, SendID string
	Scope                 CareerScope
	Disclosure            CareerEvaluationRunDisclosure
	RequestDigest         string
	DeadlineAt            time.Time
}

func (CareerEvaluationRunDispatch) String() string {
	return "private live evaluation dispatch [redacted]"
}
func (CareerEvaluationRunDispatch) GoString() string {
	return "private live evaluation dispatch [redacted]"
}
func (CareerEvaluationRunDispatch) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }
