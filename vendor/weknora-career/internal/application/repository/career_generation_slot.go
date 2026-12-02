package repository

import (
	"errors"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"reflect"
	"time"
)

func generationSlot(tx *gorm.DB, s types.CareerScope, composition string, operations ...string) (*types.CareerGenerationSlot, error) {
	op, e := generationExpectedOperation(operations, false)
	if e != nil {
		return nil, e
	}
	row := &types.CareerGenerationSlot{Operation: op, TenantID: s.TenantID, SubjectID: s.SubjectID, CompositionID: composition}
	// Defense in depth for preexisting history even if the caller omitted a data
	// backfill. Never silently reconstruct a head from timestamps.
	var count int64
	if e := documentScope(tx, s).Model(&types.CareerGenerationRun{}).Where("composition_id=? AND operation=?", composition, op).Count(&count).Error; e != nil {
		return nil, e
	}
	row.LegacyBlocked = count > 0
	if e := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(row).Error; e != nil {
		return nil, e
	}
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("composition_id=? AND operation=?", composition, op).Take(row).Error; e != nil {
		return nil, e
	}
	return row, nil
}
func generationSlotPermission(tx *gorm.DB, s types.CareerScope, slot *types.CareerGenerationSlot, parent string, revision int, now time.Time) (bool, error) {
	if slot.LegacyBlocked {
		return false, types.ErrCareerGenerationLegacyBlocked
	}
	if slot.HeadRunID == nil {
		if slot.Epoch != 0 || parent != "" {
			return false, types.ErrCareerConflict
		}
		return false, nil
	}
	head, e := generationFind(tx, s, *slot.HeadRunID)
	if e != nil {
		return false, e
	}
	if e = generationExpire(tx, head, now); e != nil {
		return false, e
	}
	if head.Operation != slot.Operation {
		return false, types.ErrCareerConflict
	}
	if !types.CareerGenerationTerminal(head.Status) {
		return false, types.ErrCareerConflict
	}
	if slot.Operation == types.CareerGenerationRewrite {
		if parent != head.ID || head.Attempt >= types.CareerGenerationMaxAttempts {
			return false, types.ErrCareerConflict
		}
		return head.SendConsumedAt != nil, nil
	}
	if head.Status == types.CareerGenerationSucceeded && head.BoundaryRevision == revision {
		if parent != "" {
			return false, types.ErrCareerConflict
		}
		return false, nil
	}
	if parent != head.ID || head.Attempt >= types.CareerGenerationMaxAttempts {
		return false, types.ErrCareerConflict
	}
	return head.SendConsumedAt != nil, nil
}
func generationSlotGuard(tx *gorm.DB, s types.CareerScope, in types.CareerGenerationCreate, now time.Time) (*types.CareerGenerationSlot, error) {
	slot, e := generationSlot(tx, s, in.CompositionID, in.Operation)
	if e != nil {
		return nil, e
	}
	// Zero-value internal commands can create only an initial empty slot; they
	// cannot reset attempt counters or sidestep a newer disclosure.
	if in.ExpectedSlotEpoch == nil {
		if slot.Epoch != 0 || slot.HeadRunID != nil || in.ExpectedHeadRunID != nil {
			return nil, types.ErrCareerGenerationDisclosureStale
		}
	} else if *in.ExpectedSlotEpoch != slot.Epoch || !reflect.DeepEqual(in.ExpectedHeadRunID, slot.HeadRunID) {
		return nil, types.ErrCareerGenerationDisclosureStale
	}
	warning, e := generationSlotPermission(tx, s, slot, in.ParentRunID, in.BoundaryRevision, now)
	if e != nil {
		return nil, e
	}
	if warning != in.PriorDeliveryMayHaveOccurred {
		return nil, types.ErrCareerGenerationDisclosureStale
	}
	return slot, nil
}
func generationSlotAdvance(tx *gorm.DB, s types.CareerScope, slot *types.CareerGenerationSlot, run string) error {
	result := documentScope(tx, s).Model(&types.CareerGenerationSlot{}).Where("composition_id=? AND operation=? AND epoch=? AND legacy_blocked=FALSE", slot.CompositionID, slot.Operation, slot.Epoch).Updates(map[string]any{"epoch": slot.Epoch + 1, "head_run_id": run})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return types.ErrCareerConflict
	}
	return nil
}

// Worker checks never create/backfill slots or infer authority from history.
func generationSlotLive(tx *gorm.DB, run *types.CareerGenerationRun) (bool, error) {
	var slot types.CareerGenerationSlot
	e := documentScope(tx, generationScope(run)).Where("composition_id=? AND operation=?", run.CompositionID, run.Operation).Take(&slot).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	return !slot.LegacyBlocked && slot.HeadRunID != nil && *slot.HeadRunID == run.ID && slot.Epoch > 0, nil
}
