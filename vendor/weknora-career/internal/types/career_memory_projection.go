package types

import (
	"errors"
	"time"
)

var ErrCareerProjectionInvalid = errors.New("invalid private memory projection")

// Trusted repository commands only. Recipient and request hashes must be
// rebuilt by the service, never accepted as browser authority.
type CareerProjectionPrepare struct {
	MemoryID, Purpose, RecipientDigest, Destination string
	ExpectedRevision                                int64
	UseUntil                                        time.Time
}
type CareerProjectionConfirm struct {
	IntentID, RequestKey, RecipientDigest string
	ExplicitConfirm                       bool
}
type CareerProjectionIntent struct {
	ID, MemoryID, Purpose, Destination string
	MemoryRevision                     int64
	Content                            string
	UseUntil, ExpiresAt                time.Time
}

func (CareerProjectionIntent) String() string   { return "private projection preview [redacted]" }
func (CareerProjectionIntent) GoString() string { return "private projection preview [redacted]" }

// This row is both the separate consent and its durable cleanup outbox. It
// deliberately contains no memory body and has no cascading canonical FK.
type CareerMemoryProjection struct {
	ID, IntentID, MemoryID, Purpose, RecipientDigest, Destination, BodySHA256, ModelID string
	TenantID                                                                           uint64
	SubjectID                                                                          string
	MemoryRevision                                                                     int64
	UseUntil, CreatedAt                                                                time.Time
	RequestKey                                                                         string
	MembershipID                                                                       uint64
	MembershipUpdatedAt, UserUpdatedAt                                                 time.Time
	RetiredAt, SendStartedAt, AcknowledgedAt, ReadyAt                                  *time.Time
	SendToken, LeaseToken                                                              *string
	LeaseUntil                                                                         *time.Time
	LeaseSettled                                                                       bool
	CleanupState, ErrorCode                                                            string
	Attempts                                                                           int64
	NextCheckAt                                                                        time.Time
}

func (CareerMemoryProjection) TableName() string            { return "career_memory_projections" }
func (CareerMemoryProjection) String() string               { return "private memory projection [redacted]" }
func (CareerMemoryProjection) GoString() string             { return "private memory projection [redacted]" }
func (CareerMemoryProjection) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

type CareerProjectionLease struct {
	ID    string `json:"-"`
	Token string `json:"-"`
}

func (CareerProjectionLease) String() string   { return "private projection lease [redacted]" }
func (CareerProjectionLease) GoString() string { return "private projection lease [redacted]" }

// Matching requires exact body hash, present metadata and visible exact Ref.
// AllAbsent requires all three absence observations without dependency errors.
// These are not atomic remote snapshots or backup/physical-erasure certificates.
type CareerProjectionObservation struct {
	Matching, AllAbsent bool
}
