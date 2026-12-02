package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Worker ownership comes only from a persisted immutable run. Acquire the same
// owner lock as every source writer before locking the run, avoiding lock-order
// inversions with cancellation, source deletion and membership revocation.
func (r *careerEvaluationRunRepository) work(ctx context.Context, id string, f func(*gorm.DB, types.CareerScope, *types.CareerEvaluationRunRecord) error) error {
	if !structureID(id) {
		return types.ErrCareerNotFound
	}
	db, e := (&careerProjectionRepository{r.db}).workerDB(ctx)
	if e != nil {
		return e
	}
	bounded, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	return db.WithContext(bounded).Transaction(func(tx *gorm.DB) error {
		var owner struct {
			TenantID  uint64
			SubjectID string
		}
		if e := tx.Model(&types.CareerEvaluationRunRecord{}).Select("tenant_id,subject_id").Where("id=?", id).Take(&owner).Error; e != nil {
			return structureNotFound(e)
		}
		s := types.CareerScope{TenantID: owner.TenantID, SubjectID: owner.SubjectID}
		if e := lockCareerSourceOwner(tx, s); e != nil {
			return e
		}
		row, e := erFind(tx, s, id)
		if e != nil {
			return e
		}
		owned := types.WithPrincipal(context.WithValue(bounded, types.TenantIDContextKey, s.TenantID), types.Principal{Type: types.PrincipalWebUser, ID: strings.TrimPrefix(s.SubjectID, "web_user:"), ActingVia: "career-evaluation-run:" + id})
		return f(tx.WithContext(owned), s, row)
	})
}
func erLease(row *types.CareerEvaluationRunRecord, lease types.CareerEvaluationRunLease, now time.Time) bool {
	return row.Status == "running" && row.ID == lease.ID && row.LeaseToken != nil && *row.LeaseToken == lease.Token && row.LeaseUntil != nil && now.Before(*row.LeaseUntil) && row.DeadlineAt != nil && now.Before(*row.DeadlineAt)
}
func erRenew(tx *gorm.DB, row *types.CareerEvaluationRunRecord, now time.Time) error {
	until := now.Add(60 * time.Second)
	if row.DeadlineAt.Before(until) {
		until = *row.DeadlineAt
	}
	row.LeaseUntil, row.UpdatedAt = &until, now
	return tx.Save(row).Error
}
func (r *careerEvaluationRunRepository) Claim(ctx context.Context, id, recipient string) (out *types.CareerEvaluationRunLease, err error) {
	if !validExtractionDigest(recipient) {
		return nil, types.ErrCareerEvaluationInvalid
	}
	err = r.work(ctx, id, func(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRunRecord) error {
		if e := erSettle(tx, s, row, recipient); e != nil {
			return e
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		if row.Status != "queued" && row.Status != "running" {
			return nil
		}
		if row.LeaseUntil != nil && now.Before(*row.LeaseUntil) {
			return nil
		}
		// A prior lease may have transmitted. Its sending case becomes unknown;
		// only never-consumed pending cases are eligible under the original consent.
		if e = documentScope(tx, s).Model(&types.CareerEvaluationRunCaseRecord{}).Where("run_id=? AND status='sending'", id).Updates(map[string]any{"status": "unknown", "safe_code": "lease_lost"}).Error; e != nil {
			return e
		}
		token := uuid.NewString()
		row.Status, row.LeaseToken = "running", &token
		if e = erRenew(tx, row, now); e != nil {
			return e
		}
		out = &types.CareerEvaluationRunLease{ID: id, Token: token}
		return nil
	})
	return
}
func (r *careerEvaluationRunRepository) Native(ctx context.Context, lease types.CareerEvaluationRunLease, recipient string) error {
	return r.work(ctx, lease.ID, func(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRunRecord) error {
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		if !erLease(row, lease, now) {
			return types.ErrCareerConflict
		}
		if e = erFresh(tx, s, row, recipient); e != nil {
			return e
		}
		if row.NativeStatus == "succeeded" {
			if !erValidNative(row.Native, row.Disclosure) {
				return types.ErrCareerConflict
			}
			return nil
		}
		if row.NativeStatus != "pending" {
			return types.ErrCareerConflict
		}
		batch, e := r.native(tx, s, row.DatasetID, row.DatasetRevision, row.Disclosure.Purpose, row.Disclosure.K)
		if e != nil {
			return e
		}
		if !erValidNative(batch, row.Disclosure) {
			return types.ErrCareerConflict
		}
		// Temporary DDL, all queries and explicit DROP happen inside this same tx.
		// A failed final fence rolls back results and every private physical object.
		if e = erFresh(tx, s, row, recipient); e != nil {
			return e
		}
		now, e = projectionNow(tx)
		if e != nil {
			return e
		}
		if !erLease(row, lease, now) {
			return types.ErrCareerConflict
		}
		row.Native, row.NativeStatus = batch, "succeeded"
		return erRenew(tx, row, now)
	})
}
func erFinishRun(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRunRecord, now time.Time) error {
	cases, e := erCases(tx, s, row.ID)
	if e != nil {
		return e
	}
	partial := false
	for _, c := range cases {
		if c.Status == "pending" || c.Status == "sending" {
			return nil
		}
		partial = partial || c.Status != "succeeded"
	}
	row.Status = "succeeded"
	if partial {
		row.Status = "partial"
	}
	row.LeaseToken, row.LeaseUntil = nil, nil
	row.UpdatedAt = now
	return tx.Save(row).Error
}
func (r *careerEvaluationRunRepository) Consume(ctx context.Context, lease types.CareerEvaluationRunLease, recipient string) (out *types.CareerEvaluationRunDispatch, err error) {
	err = r.work(ctx, lease.ID, func(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRunRecord) error {
		if e := erSettle(tx, s, row, recipient); e != nil {
			return e
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		if !erLease(row, lease, now) {
			return nil
		}
		if row.NativeStatus != "succeeded" || !erValidNative(row.Native, row.Disclosure) {
			return types.ErrCareerConflict
		}
		var active int64
		if e = documentScope(tx, s).Model(&types.CareerEvaluationRunCaseRecord{}).Where("run_id=? AND status='sending'", row.ID).Count(&active).Error; e != nil {
			return e
		}
		if active != 0 {
			return types.ErrCareerConflict
		}
		var c types.CareerEvaluationRunCaseRecord
		q := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("run_id=? AND status='pending'", row.ID).Order("position").Limit(1).Find(&c)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected == 0 {
			return erFinishRun(tx, s, row, now)
		}
		if c.Position < 0 || c.Position >= len(row.Disclosure.Cases) || row.Disclosure.Cases[c.Position].CaseID != c.CaseID {
			return types.ErrCareerConflict
		}
		reason, e := careerAdmitModelRequest(tx, s, "evaluation_recall", c.ID, c.ModelID, false)
		if e != nil {
			return e
		}
		if reason != "" {
			return erStop(tx, s, row, "failed", reason, now)
		}
		deadline := now.Add(20 * time.Second)
		if row.DeadlineAt.Before(deadline) {
			deadline = *row.DeadlineAt
		}
		c.Status, c.SendConsumedAt, c.DeadlineAt, c.LeaseToken = "sending", &now, &deadline, &lease.Token
		if e = tx.Save(&c).Error; e != nil {
			return e
		}
		if e = erRenew(tx, row, now); e != nil {
			return e
		}
		out = &types.CareerEvaluationRunDispatch{RunID: row.ID, CaseID: c.CaseID, SendID: c.ID, Scope: s, Disclosure: row.Disclosure, RequestDigest: c.RequestDigest, DeadlineAt: deadline}
		return nil
	})
	return
}
func erSendCase(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRunRecord, lease types.CareerEvaluationRunLease, caseID string) (*types.CareerEvaluationRunCaseRecord, error) {
	var c types.CareerEvaluationRunCaseRecord
	e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("run_id=? AND case_id=?", row.ID, caseID).Take(&c).Error
	if e != nil {
		return nil, structureNotFound(e)
	}
	if c.Status != "sending" || c.SendConsumedAt == nil || c.LeaseToken == nil || *c.LeaseToken != lease.Token {
		return nil, types.ErrCareerConflict
	}
	return &c, nil
}
func (r *careerEvaluationRunRepository) Check(ctx context.Context, lease types.CareerEvaluationRunLease, caseID, recipient string) error {
	var denied bool
	e := r.work(ctx, lease.ID, func(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRunRecord) error {
		if e := erSettle(tx, s, row, recipient); e != nil {
			return e
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		if !erLease(row, lease, now) {
			denied = true
			return nil
		}
		c, e := erSendCase(tx, s, row, lease, caseID)
		if e != nil {
			return e
		}
		allowed, e := careerContinueModelRequest(tx, s, "evaluation_recall", c.ID)
		if e != nil {
			return e
		}
		if !allowed || c.DeadlineAt == nil || !now.Before(*c.DeadlineAt) {
			denied = true
			return tx.Model(c).Updates(map[string]any{"status": "unknown", "safe_code": "configuration_changed"}).Error
		}
		return nil
	})
	if e == nil && denied {
		return types.ErrCareerConflict
	}
	return e
}
func erSafeCode(code string) bool {
	switch code {
	case "", "provider_failed", "cancelled", "configuration_changed", "invalid_output", "expired", "context_changed", "lease_lost", "native_failed", "capacity_limit":
		return true
	}
	return false
}
func (r *careerEvaluationRunRepository) Complete(ctx context.Context, lease types.CareerEvaluationRunLease, caseID, recipient string, hits []types.CareerEvaluationRankedHit, elapsed float64, code string) error {
	if !erSafeCode(code) || !erFiniteMS(elapsed) {
		return types.ErrCareerEvaluationInvalid
	}
	return r.work(ctx, lease.ID, func(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRunRecord) error {
		if e := erSettle(tx, s, row, recipient); e != nil {
			return e
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		if !erLease(row, lease, now) {
			return nil
		}
		c, e := erSendCase(tx, s, row, lease, caseID)
		if e != nil {
			// A monitoring cancellation may already have settled this exact send.
			if errors.Is(e, types.ErrCareerConflict) {
				return nil
			}
			return e
		}
		allowed, e := careerContinueModelRequest(tx, s, "evaluation_recall", c.ID)
		if e != nil {
			return e
		}
		if !allowed || c.DeadlineAt == nil || !now.Before(*c.DeadlineAt) {
			code = "configuration_changed"
		}
		if code == "" && !erValidHits(hits, row.Disclosure) {
			code = "invalid_output"
		}
		c.Status, c.SafeCode, c.QueryElapsedMS = "unknown", code, &elapsed
		if code == "" {
			c.Status, c.Hits = "succeeded", hits
		}
		if e = tx.Save(c).Error; e != nil {
			return e
		}
		return erFinishRun(tx, s, row, now)
	})
}
func (r *careerEvaluationRunRepository) Release(ctx context.Context, lease types.CareerEvaluationRunLease) error {
	return r.work(ctx, lease.ID, func(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRunRecord) error {
		if row.Status != "running" || row.LeaseToken == nil || *row.LeaseToken != lease.Token {
			return nil
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		if e = documentScope(tx, s).Model(&types.CareerEvaluationRunCaseRecord{}).Where("run_id=? AND status='sending'", row.ID).Updates(map[string]any{"status": "unknown", "safe_code": "lease_lost"}).Error; e != nil {
			return e
		}
		if e = erFinishRun(tx, s, row, now); e != nil {
			return e
		}
		if row.Status != "running" {
			return nil
		}
		row.Status, row.LeaseToken, row.LeaseUntil, row.UpdatedAt = "queued", nil, nil, now
		return tx.Save(row).Error
	})
}
func (r *careerEvaluationRunRepository) Fail(ctx context.Context, lease types.CareerEvaluationRunLease, code string) error {
	if !erSafeCode(code) {
		return types.ErrCareerEvaluationInvalid
	}
	return r.work(ctx, lease.ID, func(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRunRecord) error {
		if row.Status != "running" || row.LeaseToken == nil || *row.LeaseToken != lease.Token {
			return nil
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		if row.NativeStatus == "pending" {
			row.NativeStatus = "failed"
		}
		return erStop(tx, s, row, "failed", code, now)
	})
}
func (r *careerEvaluationRunRepository) Pending(ctx context.Context) ([]string, error) {
	db, e := (&careerProjectionRepository{r.db}).workerDB(ctx)
	if e != nil {
		return nil, e
	}
	out := []string{}
	e = db.Model(&types.CareerEvaluationRunRecord{}).Where("status='queued' OR (status='running' AND lease_until<=clock_timestamp())").Order("created_at,id").Limit(100).Pluck("id", &out).Error
	return out, e
}
