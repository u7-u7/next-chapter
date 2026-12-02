package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func (r *careerProjectionRepository) workerDB(ctx context.Context) (*gorm.DB, error) {
	if e := extractionWorkerContext(ctx); e != nil {
		return nil, e
	}
	if r == nil || r.db == nil || r.db.Statement == nil {
		return nil, types.ErrCareerProjectionInvalid
	}
	if _, nested := r.db.Statement.ConnPool.(gorm.TxCommitter); nested {
		return nil, types.ErrCareerProjectionInvalid
	}
	return r.db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx), nil
}

func (r *careerProjectionRepository) workerTransaction(ctx context.Context, fn func(*gorm.DB) error) error {
	db, e := r.workerDB(ctx)
	if e != nil {
		return e
	}
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return db.WithContext(bounded).Transaction(fn)
}

func (r *careerProjectionRepository) Claim(ctx context.Context) (*types.CareerProjectionLease, error) {
	var out *types.CareerProjectionLease
	e := r.workerTransaction(ctx, func(tx *gorm.DB) error {
		if e := tx.Exec("DELETE FROM career_memory_projection_intents WHERE id IN (SELECT id FROM career_memory_projection_intents WHERE consumed_at IS NULL AND expires_at<=clock_timestamp() ORDER BY expires_at,id LIMIT 100 FOR UPDATE SKIP LOCKED)").Error; e != nil {
			return e
		}
		var row types.CareerMemoryProjection
		q := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("cleanup_state<>'verified' AND (next_check_at<=clock_timestamp() OR (retired_at IS NULL AND use_until<=clock_timestamp())) AND (lease_until IS NULL OR lease_until<=clock_timestamp())").Order("next_check_at,id").Limit(1).Find(&row)
		if q.Error != nil || q.RowsAffected == 0 {
			return q.Error
		}
		token := uuid.NewString()
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		if e := tx.Model(&row).Updates(map[string]any{"lease_token": token, "lease_settled": row.AcknowledgedAt != nil, "lease_until": now.Add(30 * time.Second), "attempts": row.Attempts + 1}).Error; e != nil {
			return e
		}
		out = &types.CareerProjectionLease{ID: row.ID, Token: token}
		return nil
	})
	return out, e
}

// Match owner transaction lock order before locking the outbox. A user/member
// deletion may itself update this outbox from its row trigger.
func projectionWorkerRow(tx *gorm.DB, lease types.CareerProjectionLease) (*types.CareerMemoryProjection, error) {
	if !structureID(lease.ID) || !structureID(lease.Token) {
		return nil, types.ErrCareerProjectionInvalid
	}
	var identity types.CareerMemoryProjection
	if e := tx.Where("id=?", lease.ID).Take(&identity).Error; e != nil {
		return nil, structureNotFound(e)
	}
	s := types.CareerScope{TenantID: identity.TenantID, SubjectID: identity.SubjectID}
	var quota types.CareerSourceQuota
	quotaError := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&quota).Error
	if quotaError != nil && !errors.Is(quotaError, gorm.ErrRecordNotFound) {
		return nil, quotaError
	}
	if _, e := careerActiveMembership(tx, s, true); e != nil && !errors.Is(e, types.ErrCareerForbidden) {
		return nil, e
	}
	if _, e := preferenceRow(tx, s); e != nil {
		return nil, e
	}
	row, e := projectionFind(tx, s, lease.ID)
	if e != nil {
		return nil, e
	}
	// Tenant erasure also erases the quota lock row. Cleanup must not recreate
	// it, and absence cannot be used to admit a new body send without that lock.
	if quotaError != nil && row.RetiredAt == nil {
		now, e := projectionNow(tx)
		if e != nil {
			return nil, e
		}
		if e = projectionRetire(tx, row, now); e != nil {
			return nil, e
		}
	}
	return row, nil
}
func projectionLeaseCurrent(row *types.CareerMemoryProjection, lease types.CareerProjectionLease, now time.Time) bool {
	return row.LeaseToken != nil && *row.LeaseToken == lease.Token && row.LeaseUntil != nil && now.Before(*row.LeaseUntil)
}

func (r *careerProjectionRepository) Work(ctx context.Context, lease types.CareerProjectionLease, recipient string) (*types.CareerMemoryProjection, error) {
	if !validExtractionDigest(recipient) {
		return nil, types.ErrCareerProjectionInvalid
	}
	var out *types.CareerMemoryProjection
	e := r.workerTransaction(ctx, func(tx *gorm.DB) error {
		row, e := projectionWorkerRow(tx, lease)
		if e != nil {
			return e
		}
		now, e := projectionNow(tx)
		if e != nil || !projectionLeaseCurrent(row, lease, now) {
			return e
		}
		if _, e = projectionCanonical(tx, row, recipient, now); e != nil {
			return e
		}
		if row.RecipientDigest != recipient {
			return tx.Model(row).Update("error_code", "recipient_unavailable").Error
		}
		out = row
		return nil
	})
	return out, e
}

func (r *careerProjectionRepository) ConsumeWrite(ctx context.Context, lease types.CareerProjectionLease, recipient string) (*types.CareerMemorySnapshot, error) {
	if !validExtractionDigest(recipient) {
		return nil, types.ErrCareerProjectionInvalid
	}
	var out *types.CareerMemorySnapshot
	e := r.workerTransaction(ctx, func(tx *gorm.DB) error {
		row, e := projectionWorkerRow(tx, lease)
		if e != nil {
			return e
		}
		now, e := projectionNow(tx)
		if e != nil || !projectionLeaseCurrent(row, lease, now) || row.SendStartedAt != nil {
			return e
		}
		memory, e := projectionCanonical(tx, row, recipient, now)
		if e != nil || memory == nil {
			return e
		}
		// The ledger's UsesMemory flag gates optional interview context. A
		// projection has separate consent but still obeys global sending/budget.
		scope := types.CareerScope{TenantID: row.TenantID, SubjectID: row.SubjectID}
		reason, e := careerAdmitModelRequest(tx, scope, "openviking_projection", row.ID, row.ModelID, false)
		if e != nil {
			return e
		}
		if reason == "capacity_limit" {
			return tx.Model(row).Updates(map[string]any{"error_code": "capacity_limit", "next_check_at": now.Add(time.Minute), "lease_token": nil, "lease_settled": false, "lease_until": nil}).Error
		}
		if reason != "" {
			return projectionRetire(tx, row, now)
		}
		q := tx.Model(row).Where("retired_at IS NULL AND send_started_at IS NULL AND use_until>clock_timestamp() AND lease_until>clock_timestamp()").Updates(map[string]any{"send_started_at": now, "send_token": lease.Token, "error_code": "write_unknown"})
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return types.ErrCareerConflict // rolls back admission too; no body escapes
		}
		out = memory
		return nil
	})
	return out, e
}

func (r *careerProjectionRepository) Complete(ctx context.Context, lease types.CareerProjectionLease, observation types.CareerProjectionObservation, acknowledged bool) error {
	if observation.Matching && observation.AllAbsent {
		return types.ErrCareerProjectionInvalid
	}
	return r.workerTransaction(ctx, func(tx *gorm.DB) error {
		row, e := projectionWorkerRow(tx, lease)
		if e != nil {
			return e
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		// An original sender may report a known completion after retirement or
		// lease loss. Record that fact, but never let it restore authorization.
		if acknowledged && row.SendToken != nil && *row.SendToken == lease.Token && row.AcknowledgedAt == nil {
			updates := map[string]any{"acknowledged_at": now}
			if row.RetiredAt != nil {
				updates["cleanup_state"], updates["next_check_at"] = "pending", now
			}
			if e = tx.Model(row).Updates(updates).Error; e != nil {
				return e
			}
			row.AcknowledgedAt = &now
		}
		if !projectionLeaseCurrent(row, lease, now) {
			return nil
		}
		memory, e := projectionCanonical(tx, row, row.RecipientDigest, now)
		if e != nil {
			return e
		}
		now, e = projectionNow(tx)
		if e != nil || !projectionLeaseCurrent(row, lease, now) {
			return e
		}
		updates := map[string]any{"lease_token": nil, "lease_settled": false, "lease_until": nil, "next_check_at": now.Add(2 * time.Second)}
		if row.RetiredAt != nil {
			return projectionCleanupObservation(tx, row, now, observation, updates)
		}
		if memory != nil && row.SendStartedAt != nil && observation.Matching {
			updates["ready_at"], updates["error_code"], updates["next_check_at"] = now, "", now.Add(30*time.Second)
		} else {
			updates["ready_at"], updates["error_code"] = nil, "write_unknown"
		}
		return tx.Model(row).Updates(updates).Error
	})
}

func projectionCleanupObservation(tx *gorm.DB, row *types.CareerMemoryProjection, now time.Time, observation types.CareerProjectionObservation, updates map[string]any) error {
	updates["cleanup_state"], updates["error_code"] = "pending", "cleanup_unavailable"
	if observation.AllAbsent {
		updates["cleanup_state"], updates["error_code"], updates["next_check_at"] = "observed_absent", "", now.Add(30*time.Second)
		// Acknowledgement arriving AFTER this cleanup started cannot certify an
		// earlier absence observation: the old write may have committed in between.
		settledBeforeLease := row.LeaseSettled && row.AcknowledgedAt != nil
		if row.SendStartedAt == nil || settledBeforeLease {
			updates["cleanup_state"] = "verified"
		}
	}
	return tx.Model(row).Updates(updates).Error
}
