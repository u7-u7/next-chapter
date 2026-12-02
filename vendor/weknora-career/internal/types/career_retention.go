package types

import (
	"errors"
	"time"
)

var (
	ErrCareerRetentionInvalid      = errors.New("invalid private retention policy")
	ErrCareerRetentionUnavailable  = errors.New("private retention maintenance unavailable")
	ErrCareerRetentionPreviewStale = errors.New("private retention preview changed or expired")
	ErrCareerRetentionLimit        = errors.New("private retention capacity exceeded")
)

const CareerRetentionScope = "sources/v1"
const CareerRetentionMaxDays = 3650

// Zero days retains that source kind. Configuration is independent of model
// permissions; only confirmed automatic cleanup may remove sources/dependants.
type CareerRetentionFields struct {
	ResumeDays int `json:"resume_days"`
	JobDays    int `json:"job_days"`
}

type CareerRetentionPolicy struct {
	Revision int64 `json:"revision"`
	Enabled  bool  `json:"enabled"`
	CareerRetentionFields
	CreatedAt *time.Time `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`
}

type CareerRetentionEvent struct {
	ID                      string                     `json:"id"`
	Kind                    string                     `json:"kind"`
	RootHash                string                     `json:"root_hash"`
	PolicyRevision          int64                      `json:"policy_revision"`
	DeletedAt               time.Time                  `json:"deleted_at"`
	ImpactCounts            CareerDeletionImpactCounts `json:"impact_counts"`
	DeliveryMayHaveOccurred bool                       `json:"delivery_may_have_occurred"`
}

type CareerRetentionProgress struct {
	DeletedSources           int64                  `json:"deleted_sources"`
	LastRunAt                *time.Time             `json:"last_run_at"`
	LastSafeCode             string                 `json:"last_safe_code"`
	PendingNativeCleanup     int64                  `json:"pending_native_cleanup"`
	PendingProjectionCleanup int64                  `json:"pending_projection_cleanup"`
	Recent                   []CareerRetentionEvent `json:"recent"`
}

type CareerRetentionPage struct {
	Scope                string                  `json:"scope"`
	Policy               CareerRetentionPolicy   `json:"policy"`
	Progress             CareerRetentionProgress `json:"progress"`
	MaintenanceAvailable bool                    `json:"maintenance_available"`
}

type CareerRetentionSettingsWrite struct {
	ExpectedRevision int64 `json:"expected_revision"`
	CareerRetentionFields
}

type CareerRetentionAsset struct {
	Target                  CareerDeletionTarget       `json:"target"`
	Title                   string                     `json:"title"`
	LastUpdatedAt           time.Time                  `json:"last_updated_at"`
	DueAt                   time.Time                  `json:"due_at"`
	ImpactCounts            CareerDeletionImpactCounts `json:"impact_counts"`
	Items                   []CareerDeletionImpactItem `json:"items"`
	DeliveryMayHaveOccurred bool                       `json:"delivery_may_have_occurred"`
}

type CareerRetentionPreview struct {
	ID               string `json:"id"`
	Scope            string `json:"scope"`
	ExpectedRevision int64  `json:"expected_revision"`
	CareerRetentionFields
	Digest    string                 `json:"digest"`
	Assets    []CareerRetentionAsset `json:"assets"`
	CreatedAt time.Time              `json:"created_at"`
	ExpiresAt time.Time              `json:"expires_at"`
}

type CareerRetentionConfirmWrite struct {
	ExpectedDigest                  string `json:"expected_digest"`
	ExplicitAutomaticCascadeConsent bool   `json:"explicit_automatic_cascade_consent"`
	IdempotencyKey                  string `json:"idempotency_key"`
}

type CareerRetentionConfirm struct {
	ExpectedDigest                  string
	RequestKey                      string
	ExplicitAutomaticCascadeConsent bool
	ActivationAllowed               bool
}

type CareerRetentionConfirmation struct {
	AppliedRevision int64               `json:"applied_revision"`
	Page            CareerRetentionPage `json:"page"`
}
