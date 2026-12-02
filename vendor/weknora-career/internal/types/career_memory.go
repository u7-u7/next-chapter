package types

import (
	"errors"
	"time"
)

const (
	CareerMemoryOrigin           = "manual_candidate"
	CareerMemoryPending          = "pending"
	CareerMemoryConfirmed        = "confirmed"
	CareerMemoryMaxContentRunes  = MemoryContentMaxRunes
	CareerMemoryMaxSources       = 5
	CareerMemoryMaxRecords       = 100
	CareerMemoryMaxRevisions     = 100
	CareerMemoryMaxRequestBytes  = 16 * 1024
	CareerMemoryMaxSnapshotBytes = 64 * 1024
	CareerMemoryMaxOwnerBytes    = 100 * 1024 * 1024
)

var (
	ErrCareerMemoryInvalid = errors.New("invalid private career memory")
	ErrCareerMemoryLimit   = errors.New("private career memory capacity exceeded")
)

// Only the fields for Kind are accepted. No caller-provided quotes or owner.
// The complete source set is immutable after creation in this first contract.
type CareerMemorySourceRef struct {
	Kind          string `json:"kind"`
	ReportID      string `json:"report_id,omitempty"`
	Revision      int64  `json:"revision,omitempty"`
	RequirementID string `json:"requirement_id,omitempty"`
	RunID         string `json:"run_id,omitempty"`
	DimensionID   string `json:"dimension_id,omitempty"`
	RoadmapID     string `json:"roadmap_id,omitempty"`
	CheckinID     string `json:"checkin_id,omitempty"`
}
type CareerMemoryContent struct {
	Kind    string `json:"kind"`
	Content string `json:"content"`
}

// Native personalization policy, separate from any model or external-send consent.
// Nil means private storage only, including historical rows confirmed before it existed.
type CareerMemoryUsagePolicy struct {
	Purposes []string  `json:"purposes"`
	UseUntil time.Time `json:"use_until"`
}

func (CareerMemoryUsagePolicy) String() string   { return "private memory usage policy [redacted]" }
func (CareerMemoryUsagePolicy) GoString() string { return "private memory usage policy [redacted]" }

type CareerMemorySnapshot struct {
	UsagePolicy *CareerMemoryUsagePolicy `json:"usage_policy,omitempty"`
	ID          string                   `json:"id"`
	Revision    int64                    `json:"revision"`
	CareerMemoryContent
	Status            string                  `json:"status"`
	Origin            string                  `json:"origin"`
	SourceRefs        []CareerMemorySourceRef `json:"source_refs"`
	ConfirmedRevision *int64                  `json:"confirmed_revision"`
	CreatedAt         time.Time               `json:"created_at"`
	UpdatedAt         time.Time               `json:"updated_at"`
}

// Current observation, never persisted as proof about a historical snapshot.
// Eligibility requires per-use owner, revision, source and policy checks; these
// observations do not authorize model transmission.
type CareerMemorySourceState struct {
	Changed                bool `json:"changed"`
	MatchChanged           bool `json:"match_changed"`
	InterviewSourceChanged bool `json:"interview_source_changed"`
	RoadmapChanged         bool `json:"roadmap_changed"`
	CheckinRevoked         bool `json:"checkin_revoked"`
}
type CareerMemorySourceEvidence struct {
	Source         CareerMemorySourceRef `json:"source"`
	Classification string                `json:"classification"` // requirement_evidence | subjective_feedback | self_reported
}
type CareerMemoryView struct {
	CareerMemorySnapshot
	SourceState         CareerMemorySourceState      `json:"source_state"`
	SourceEvidence      []CareerMemorySourceEvidence `json:"source_evidence"`
	Storage             string                       `json:"storage"`              // private_db
	ContextUse          string                       `json:"context_use"`          // not_connected
	IndexState          string                       `json:"index_state"`          // not_indexed
	ExternalPublication string                       `json:"external_publication"` // never_published
}
type CareerMemorySummary struct {
	UsagePolicy *CareerMemoryUsagePolicy `json:"usage_policy,omitempty"`
	ID          string                   `json:"id"`
	Revision    int64                    `json:"revision"`
	CareerMemoryContent
	Status      string                  `json:"status"`
	SourceState CareerMemorySourceState `json:"source_state"`
	UpdatedAt   time.Time               `json:"updated_at"`
}
type CareerMemoryRevisionSummary struct {
	Revision  int64     `json:"revision"`
	Operation string    `json:"operation"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}
type CareerMemoryCreateWrite struct {
	CareerMemoryContent
	SourceRefs     []CareerMemorySourceRef `json:"source_refs"`
	IdempotencyKey string                  `json:"idempotency_key"`
}
type CareerMemoryEditWrite struct {
	CareerMemoryContent
	ExpectedRevision int64  `json:"expected_revision"`
	IdempotencyKey   string `json:"idempotency_key"`
}
type CareerMemoryConfirmWrite struct {
	UsagePolicy      *CareerMemoryUsagePolicy `json:"usage_policy,omitempty"`
	ExpectedRevision int64                    `json:"expected_revision"`
	ExplicitConfirm  bool                     `json:"explicit_confirm"`
	IdempotencyKey   string                   `json:"idempotency_key"`
}
type CareerMemoryDeleteWrite struct {
	ExpectedRevision int64  `json:"expected_revision"`
	IdempotencyKey   string `json:"idempotency_key"`
}

// Reject uses the same body but requires pending current revision, then erases
// all private bodies. Deletion outcomes contain no old content or source IDs.
type CareerMemoryDeletionResult struct {
	Deleted             bool   `json:"deleted"`
	DatabaseState       string `json:"database_state"`       // db_absence_verified
	IndexState          string `json:"index_state"`          // not_indexed
	ExternalPublication string `json:"external_publication"` // never_published
	CacheState          string `json:"cache_state"`          // not_used
}

// Trusted commands: RequestKey is a server-derived hash, never a public DTO.
type CareerMemoryCreate struct {
	CareerMemoryContent
	SourceRefs []CareerMemorySourceRef
	RequestKey string
	Now        time.Time
}
type CareerMemoryEdit struct {
	CareerMemoryContent
	ExpectedRevision int64
	RequestKey       string
	Now              time.Time
}
type CareerMemoryConfirm struct {
	UsagePolicy      *CareerMemoryUsagePolicy `json:",omitempty"`
	ExpectedRevision int64
	ExplicitConfirm  bool
	RequestKey       string
	Now              time.Time
}
type CareerMemoryDelete struct {
	ExpectedRevision int64
	RequestKey       string
	Now              time.Time
}
