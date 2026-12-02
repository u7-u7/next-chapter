package types

import "time"

// Browser DTOs intentionally exclude owner identifiers, worker tokens and hashes.
type CareerProjectionIssue struct {
	MemoryID         string    `json:"memory_id"`
	ExpectedRevision int64     `json:"expected_revision"`
	Purpose          string    `json:"purpose"`
	UseUntil         time.Time `json:"use_until"`
}
type CareerProjectionApprove struct {
	ExplicitConfirm bool   `json:"explicit_confirm"`
	IdempotencyKey  string `json:"idempotency_key"`
}
type CareerProjectionPreview struct {
	ID             string    `json:"id"`
	MemoryID       string    `json:"memory_id"`
	MemoryRevision int64     `json:"memory_revision"`
	Content        string    `json:"content"`
	Purpose        string    `json:"purpose"`
	Destination    string    `json:"destination"`
	UseUntil       time.Time `json:"use_until"`
	ExpiresAt      time.Time `json:"expires_at"`
}
type CareerProjectionView struct {
	ID             string     `json:"id"`
	MemoryID       string     `json:"memory_id"`
	MemoryRevision int64      `json:"memory_revision"`
	Purpose        string     `json:"purpose"`
	Destination    string     `json:"destination"`
	UseUntil       time.Time  `json:"use_until"`
	CreatedAt      time.Time  `json:"created_at"`
	RetiredAt      *time.Time `json:"retired_at"`
	SendStarted    bool       `json:"send_started"`
	Acknowledged   bool       `json:"acknowledged"`
	Ready          bool       `json:"ready"`
	CleanupState   string     `json:"cleanup_state"`
	ErrorCode      string     `json:"error_code"`
}
type CareerProjectionCapabilities struct {
	Available       bool   `json:"available"`
	Reason          string `json:"reason"`
	Destination     string `json:"destination"`
	MaxUseHours     int    `json:"max_use_hours"`
	RecallAvailable bool   `json:"recall_available"`
}
