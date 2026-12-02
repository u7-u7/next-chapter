package types

import (
	"errors"
	"time"
)

var ErrCareerNativeInvalid = errors.New("invalid private native source request")
var ErrCareerNativeLimit = errors.New("private native source capacity exceeded")

const CareerNativePrivateScope = "career_private"
const CareerNativePrivateMaxPolicies = 10000
const CareerNativePrivateMaxActive = 500
const CareerNativePrivateMaxSelection = 20

// Trusted service command. No owner, source hash, policy generation or namespace input.
type CareerNativePolicyCreate struct {
	DocumentKind, DocumentID, VersionID string
	ExtractionRunID                     *string
	RequestKey                          string
	ExplicitConfirm                     bool
}
type CareerNativePolicy struct {
	ID                  string     `json:"id" gorm:"type:uuid;primaryKey"`
	TenantID            uint64     `json:"-"`
	SubjectID           string     `json:"-"`
	Scope               string     `json:"scope"`
	Generation          int64      `json:"generation"`
	Status              string     `json:"status"`
	MembershipID        uint64     `json:"-"`
	MembershipUpdatedAt time.Time  `json:"-"`
	UserUpdatedAt       time.Time  `json:"-"`
	CreatedAt           time.Time  `json:"created_at"`
	TombstonedAt        *time.Time `json:"tombstoned_at"`
}

func (CareerNativePolicy) TableName() string { return "career_native_source_policies" }

type CareerNativeSourceBinding struct {
	PolicyID                                   string `gorm:"type:uuid;primaryKey"`
	Generation                                 int64
	TenantID                                   uint64
	SubjectID                                  string
	DocumentKind                               string
	DocumentID                                 string  `gorm:"type:uuid"`
	VersionID                                  string  `gorm:"type:uuid"`
	ExtractionRunID                            *string `gorm:"type:uuid"`
	ParserVersion                              *string
	SourceSHA256, TextSHA256, SourceProvenance string
}

func (CareerNativeSourceBinding) TableName() string { return "career_native_source_bindings" }

type CareerNativePolicyReceipt struct {
	TenantID    uint64 `gorm:"primaryKey"`
	SubjectID   string `gorm:"primaryKey"`
	RequestKey  string `gorm:"primaryKey"`
	Fingerprint string
	PolicyID    *string `gorm:"type:uuid"`
}

func (CareerNativePolicyReceipt) TableName() string { return "career_native_policy_receipts" }

// Migration 149 creates pending intents. Migration 158 advances them only via
// matching native verification receipts; PendingPurges still selects pending only.
type CareerNativePurgeIntent struct {
	ID                  string `gorm:"type:uuid;primaryKey"`
	TenantID            uint64
	SubjectID           string
	PolicyID            string `gorm:"type:uuid"`
	TargetGeneration    int64
	TombstoneGeneration int64
	State               string
	CreatedAt           time.Time
}

func (CareerNativePurgeIntent) TableName() string { return "career_native_purge_intents" }

type CareerNativeSourceSelection struct {
	PolicyID   string
	Generation int64
}

// This view is NOT a transferable capability. Valid only within the repository's
// WithAuthorizedSources callback/transaction; future engines must not accept it
// as caller-supplied proof. Original source text, never human-corrected claims.
type CareerNativeAuthorizedSource struct {
	Policy  CareerNativePolicy        `json:"-"`
	Binding CareerNativeSourceBinding `json:"-"`
	Source  CareerStructureSource     `json:"-"`
}

func (CareerNativeAuthorizedSource) String() string { return "CareerNativeAuthorizedSource{redacted}" }
func (CareerNativeAuthorizedSource) GoString() string {
	return "CareerNativeAuthorizedSource{redacted}"
}
