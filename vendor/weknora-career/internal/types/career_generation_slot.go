package types

import "fmt"

var ErrCareerGenerationLegacyBlocked = fmt.Errorf("%w: legacy generation history requires review", ErrCareerConflict)
var ErrCareerGenerationDisclosureStale = fmt.Errorf("%w: generation disclosure stale", ErrCareerConflict)

// Internal disclosure sequencing only. Never a client-selected authorization.
type CareerGenerationSlot struct {
	Operation     string `gorm:"primaryKey"`
	TenantID      uint64 `gorm:"primaryKey"`
	SubjectID     string `gorm:"primaryKey"`
	CompositionID string `gorm:"type:uuid;primaryKey"`
	Epoch         int64
	HeadRunID     *string `gorm:"type:uuid"`
	LegacyBlocked bool
}

func (CareerGenerationSlot) TableName() string { return "career_composition_generation_slots" }
