package types

import (
	"errors"
	"time"
)

const (
	CareerMemoryContextProtocolVersion         = "career-interview-memory-context/v1"
	CareerMemoryContextMaxSelected             = 5
	CareerMemoryContextMaxGraphNodes           = 256
	CareerMemoryContextMaxGraphEdges           = 1024
	CareerMemoryContextMaxGraphDepth           = 16
	CareerMemoryContextMaxHistoryItems         = 256
	CareerMemoryContextMaxDisclosureBytes      = CareerInterviewMaxInputBytes
	CareerMemoryContextMaxOwnerDisclosureBytes = 100 * 1024 * 1024
	CareerMemoryContextErasedDigest            = "0000000000000000000000000000000000000000000000000000000000000000"
	CareerDeletionPreviewTTL                   = 5 * time.Minute
	CareerDeletionMaxActivePreviews            = 20
	CareerDeletionMaxRetainedPreviews          = 1000
	CareerDeletionMaxOwnerPreviewBytes         = 20 * 1024 * 1024
	CareerDeletionMaxImpactItems               = 4096
	CareerDeletionMaxPreviewBytes              = 1024 * 1024
	CareerDeletionMaxReceipts                  = 10000
)

var (
	ErrCareerMemoryContextUnavailable = errors.New("memory_context_unavailable")
	ErrCareerCascadeConsentRequired   = errors.New("requires_explicit_cascade_consent")
	ErrCareerDeletionPreviewStale     = errors.New("deletion_preview_stale")
	ErrCareerContextDeleted           = errors.New("context_deleted") // Only after owner/current-member verification.
	ErrCareerMemoryContextChanged     = errors.New("memory_context_changed")
	ErrCareerMemoryDependencyCycle    = errors.New("memory_dependency_cycle")
	ErrCareerMemoryContextLimit       = errors.New("memory_context_limit")
)

// Selection is the sole client authority offered: repository rehydrates content.
type CareerInterviewRecallSelection struct {
	QueryID      string `json:"query_id"`
	ProjectionID string `json:"projection_id"`
}
type CareerInterviewRecallContext struct {
	QueryID      string    `json:"query_id"`
	ProjectionID string    `json:"projection_id"`
	Purpose      string    `json:"purpose"`
	UseUntil     time.Time `json:"use_until"`
}
type CareerInterviewMemorySelection struct {
	Recall           *CareerInterviewRecallSelection `json:"recall,omitempty"`
	MemoryID         string                          `json:"memory_id"`
	ExpectedRevision int64                           `json:"expected_revision"`
}

// Non-evidence personalization, never allowed as source_refs/answer_refs.
type CareerInterviewSelectedMemory struct {
	UsagePolicy    *CareerMemoryUsagePolicy      `json:"usage_policy,omitempty"`
	Recall         *CareerInterviewRecallContext `json:"recall,omitempty"`
	MemoryID       string                        `json:"memory_id"`
	Revision       int64                         `json:"revision"`
	Kind           string                        `json:"kind"`
	Content        string                        `json:"content"`
	SourceEvidence []CareerMemorySourceEvidence  `json:"source_evidence"`
}

// A historical pin may no longer be current; no obsolete memory body is copied.
type CareerInterviewHistoricalMemory struct {
	UsagePolicy     *CareerMemoryUsagePolicy       `json:"usage_policy,omitempty"`
	RecallGrants    []CareerInterviewRecallContext `json:"recall_grants,omitempty"`
	MemoryID        string                         `json:"memory_id"`
	PinnedRevision  int64                          `json:"pinned_revision"`
	CurrentRevision int64                          `json:"current_revision"`
	CurrentStatus   string                         `json:"current_status"`
	Changed         bool                           `json:"changed"`
	SourceState     CareerMemorySourceState        `json:"source_state"`
	SourceEvidence  []CareerMemorySourceEvidence   `json:"source_evidence"`
	PublishedRunIDs []string                       `json:"published_run_ids"`
	MessageIDs      []string                       `json:"message_ids"`
}

// Optional pointer on legacy Input preserves byte-exact legacy JSON when nil.
type CareerInterviewMemoryContext struct {
	ProtocolVersion string                            `json:"protocol_version"`
	Selected        []CareerInterviewSelectedMemory   `json:"selected"`
	Historical      []CareerInterviewHistoricalMemory `json:"historical"`
}
type CareerInterviewWireMessage struct {
	Role    string `json:"role"` // only system/user; no tools or remote assets.
	Content string `json:"content"`
}

// Frozen server-built final message content, including fixed output-format text.
// Credentials, headers and transport settings must never be serialized here.
type CareerInterviewDisclosureSnapshot struct {
	ProtocolVersion string                       `json:"protocol_version"`
	ModelInput      CareerInterviewInput         `json:"model_input"`
	Messages        []CareerInterviewWireMessage `json:"messages"`
	CreatedAt       time.Time                    `json:"created_at"`
}

// Tombstones do not embed the ordinary run DTO or any source/model identifiers.
type CareerInterviewRunTombstone struct {
	ID                      string `json:"id"`
	Status                  string `json:"status"`
	Reason                  string `json:"reason"` // context_deleted
	DeliveryMayHaveOccurred bool   `json:"delivery_may_have_occurred"`
}
type CareerInterviewRunHistoryItem struct {
	Kind      string                       `json:"kind"` // run | tombstone; exactly one pointer is nonnil.
	Run       *CareerInterviewRunRecord    `json:"run,omitempty"`
	Tombstone *CareerInterviewRunTombstone `json:"tombstone,omitempty"`
}

// Target operation is delete, except pending-memory reject retains its semantics.
type CareerDeletionTarget struct {
	Kind             string `json:"kind"` // resume | job | match | roadmap | memory | interview
	ID               string `json:"id"`
	ExpectedRevision int64  `json:"expected_revision"`
	Operation        string `json:"operation"` // delete | reject (memory only)
}
type CareerDeletionPreviewWrite struct {
	Target CareerDeletionTarget `json:"target"`
}
type CareerDeletionImpactItem struct {
	CreatedAt               time.Time `json:"created_at"` // owner-only context for identifying affected old sessions.
	Kind                    string    `json:"kind"`       // typed root or intent/run/disclosure/message/output
	ID                      string    `json:"id"`
	Revision                int64     `json:"revision"` // zero only for nonversioned ledgers/objects
	Action                  string    `json:"action"`   // delete | erase_context | retain_opaque | retire_projection
	DeliveryMayHaveOccurred bool      `json:"delivery_may_have_occurred"`
}
type CareerDeletionImpactCounts struct {
	PublishedSessions   int `json:"published_sessions"`
	Messages            int `json:"messages"`
	Outputs             int `json:"outputs"`
	Memories            int `json:"memories"`
	Roadmaps            int `json:"roadmaps"`
	PendingIntents      int `json:"pending_intents"`
	PendingRuns         int `json:"pending_runs"`
	UnknownRuns         int `json:"unknown_runs"`
	DisclosureSnapshots int `json:"disclosure_snapshots"`
}
type CareerDeletionImpactPreview struct {
	ID        string                     `json:"id"`
	Target    CareerDeletionTarget       `json:"target"`
	Digest    string                     `json:"digest"`
	Items     []CareerDeletionImpactItem `json:"items"`
	Counts    CareerDeletionImpactCounts `json:"counts"`
	CreatedAt time.Time                  `json:"created_at"`
	ExpiresAt time.Time                  `json:"expires_at"`
}
type CareerDeletionApplyWrite struct {
	ExpectedDigest         string `json:"expected_digest"`
	ExplicitCascadeConsent bool   `json:"explicit_cascade_consent"`
	IdempotencyKey         string `json:"idempotency_key"`
}
type CareerDeletionResult struct {
	Deleted               bool   `json:"deleted"`
	DatabaseState         string `json:"database_state"`          // db_absence_verified; inspected private rows only
	ExternalDeliveryState string `json:"external_delivery_state"` // not_recalled
}

// Trusted storage commands, never HTTP-bound. Now is server time.
type CareerDeletionPreviewCreate struct {
	Target CareerDeletionTarget
	Now    time.Time
}
type CareerDeletionApply struct {
	PreviewID, ExpectedDigest, RequestKey string
	ExplicitCascadeConsent                bool
	Now                                   time.Time
}
