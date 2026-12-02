package types

import (
	"errors"
	"time"
)

var ErrCareerRecallInvalid = errors.New("invalid private memory recall")

type CareerRecallIssue struct {
	ProjectionIDs []string `json:"projection_ids"`
	Purpose       string   `json:"purpose"`
	Query         string   `json:"query"`
	TopK          int      `json:"top_k"`
}
type CareerRecallPrepare struct {
	CareerRecallIssue
	RecipientDigest, Destination string
}
type CareerRecallMemory struct {
	UsagePolicy    *CareerMemoryUsagePolicy `json:"usage_policy,omitempty"`
	ProjectionID   string                   `json:"projection_id"`
	MemoryID       string                   `json:"memory_id"`
	MemoryRevision int64                    `json:"memory_revision"`
	Kind           string                   `json:"kind"`
	Content        string                   `json:"content"`
	UseUntil       time.Time                `json:"use_until"`
}
type CareerRecallView struct {
	ID                      string               `json:"id"`
	Query                   string               `json:"query"`
	Purpose                 string               `json:"purpose"`
	Destination             string               `json:"destination"`
	TopK                    int                  `json:"top_k"`
	Status                  string               `json:"status"`
	ErrorCode               string               `json:"error_code"`
	DeliveryMayHaveOccurred bool                 `json:"delivery_may_have_occurred"`
	CreatedAt               time.Time            `json:"created_at"`
	ExpiresAt               time.Time            `json:"expires_at"`
	Selected                []CareerRecallMemory `json:"selected"`
}
type CareerRecallHit struct {
	CareerRecallMemory
	Score float64 `json:"score"`
}
type CareerRecallResult struct {
	Query     CareerRecallView  `json:"query"`
	Available bool              `json:"available"`
	Reason    string            `json:"reason"`
	Hits      []CareerRecallHit `json:"hits"`
}
type CareerRecallCandidate struct {
	ProjectionID string  `json:"projection_id"`
	Score        float64 `json:"score"`
}
type CareerRecallRef struct {
	ProjectionID, MemoryID string
	MemoryRevision         int64
}
type CareerRecallDispatch struct {
	View       CareerRecallView  `json:"-"`
	Text       string            `json:"-"`
	Refs       []CareerRecallRef `json:"-"`
	DeadlineAt time.Time         `json:"-"`
	Replayed   bool              `json:"-"`
}

func (CareerRecallIssue) String() string       { return "private recall input [redacted]" }
func (CareerRecallIssue) GoString() string     { return "private recall input [redacted]" }
func (CareerRecallPrepare) String() string     { return "private recall prepare [redacted]" }
func (CareerRecallPrepare) GoString() string   { return "private recall prepare [redacted]" }
func (CareerRecallMemory) String() string      { return "private recalled memory [redacted]" }
func (CareerRecallMemory) GoString() string    { return "private recalled memory [redacted]" }
func (CareerRecallView) String() string        { return "private recall preview [redacted]" }
func (CareerRecallView) GoString() string      { return "private recall preview [redacted]" }
func (CareerRecallHit) String() string         { return "private recall hit [redacted]" }
func (CareerRecallHit) GoString() string       { return "private recall hit [redacted]" }
func (CareerRecallResult) String() string      { return "private recall result [redacted]" }
func (CareerRecallResult) GoString() string    { return "private recall result [redacted]" }
func (CareerRecallCandidate) String() string   { return "private recall candidate [redacted]" }
func (CareerRecallCandidate) GoString() string { return "private recall candidate [redacted]" }
func (CareerRecallRef) String() string         { return "private recall reference [redacted]" }
func (CareerRecallRef) GoString() string       { return "private recall reference [redacted]" }
func (CareerRecallDispatch) String() string    { return "private recall dispatch [redacted]" }
func (CareerRecallDispatch) GoString() string  { return "private recall dispatch [redacted]" }
