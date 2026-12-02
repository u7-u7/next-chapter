package types

import (
	"errors"
	"time"
)

var (
	ErrCareerStructureLimit   = errors.New("private structured review capacity limit reached")
	ErrCareerStructureInvalid = errors.New("invalid private structured review command")
)

// CareerStructureSource is acquired from immutable, owner-scoped private rows.
// Text is exact UTF-8 source text, not normalized or a client-provided authority.
type CareerStructureSource struct {
	Basis  CareerStructureBasis
	Text   string
	Blocks []SourceBlock
}

// CareerStructureCreate is an internal command, never bound directly from JSON.
// The repository rechecks Basis against live owned source/run/output rows.
// IdempotencyKey is the SHA256 of a service-normalized nonzero UUID, never raw input.
type CareerStructureCreate struct {
	Basis          CareerStructureBasis
	Claims         []CareerStructureClaim
	Diagnostics    []CareerStructureDiagnostic
	IdempotencyKey string
}

// Storage records deliberately do not expose owner fields through the API DTO.
type CareerStructureSet struct {
	ID               string `gorm:"type:uuid;primaryKey"`
	TenantID         uint64
	SubjectID        string `gorm:"size:512"`
	DocumentID       string `gorm:"type:uuid"`
	VersionID        string `gorm:"type:uuid"`
	DocumentKind     string
	SourceSHA256     string
	TextSHA256       string
	SourceProvenance string
	ExtractionRunID  *string `gorm:"type:uuid"`
	ParserVersion    *string
	SchemaVersion    string
	RulesetVersion   string
	CurrentRevision  int
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (CareerStructureSet) TableName() string { return "career_structure_sets" }

type CareerStructureSnapshot struct {
	SetID          string `gorm:"type:uuid;primaryKey"`
	Revision       int    `gorm:"primaryKey"`
	TenantID       uint64
	SubjectID      string                      `gorm:"size:512"`
	Claims         []CareerStructureClaim      `gorm:"serializer:json;type:jsonb"`
	Diagnostics    []CareerStructureDiagnostic `gorm:"serializer:json;type:jsonb"`
	ClaimCount     int
	ConfirmedCount int
	ByteSize       int64
	CreatedAt      time.Time
}

func (CareerStructureSnapshot) TableName() string { return "career_structure_snapshots" }

// Deleted sets clear fingerprint and SetID, retaining only an opaque scoped key.
type CareerStructureReceipt struct {
	TenantID    uint64 `gorm:"primaryKey"`
	SubjectID   string `gorm:"size:512;primaryKey"`
	RequestKey  string `gorm:"size:64;primaryKey"`
	Fingerprint string
	SetID       *string `gorm:"type:uuid"`
}

func (CareerStructureReceipt) TableName() string { return "career_structure_receipts" }
