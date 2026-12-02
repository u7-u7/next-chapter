package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careeropenviking"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type careerEvaluationRunRepository struct {
	db        *gorm.DB
	native    func(*gorm.DB, types.CareerScope, string, int64, string, int) (*types.CareerEvaluationNativeBatch, error)
	available func(*gorm.DB) (bool, error)
}

func NewCareerEvaluationRunRepository(db *gorm.DB) interfaces.CareerEvaluationRunRepository {
	return &careerEvaluationRunRepository{db: db, native: evaluationNativeBatch, available: erNativeAvailable}
}

type careerEvaluationRunReceipt struct {
	TenantID                           uint64
	SubjectID, RequestKey, Fingerprint string
	RunID                              *string `gorm:"type:uuid"`
}

func (careerEvaluationRunReceipt) TableName() string { return "career_evaluation_run_receipts" }
func (r *careerEvaluationRunRepository) owned(ctx context.Context, f func(*gorm.DB, types.CareerScope) error) error {
	if ctx == nil {
		return types.ErrCareerForbidden
	}
	bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return (&careerMatchRepository{db: r.db}).transaction(bounded, f)
}
func (r *careerEvaluationRunRepository) Authorize(ctx context.Context) error {
	return r.owned(ctx, func(*gorm.DB, types.CareerScope) error { return nil })
}
func (r *careerEvaluationRunRepository) Available(ctx context.Context) (available bool, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, _ types.CareerScope) error { var e error; available, e = r.available(tx); return e })
	return
}
func erFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerEvaluationRunRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerEvaluationRunRecord
	e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&row).Error
	return &row, structureNotFound(e)
}
func erCases(tx *gorm.DB, s types.CareerScope, id string) ([]types.CareerEvaluationRunCaseRecord, error) {
	out := []types.CareerEvaluationRunCaseRecord{}
	e := documentScope(tx, s).Where("run_id=?", id).Order("position").Find(&out).Error
	return out, e
}
func erActive(row *types.CareerEvaluationRunRecord) bool {
	return row.Status == "awaiting_consent" || row.Status == "queued" || row.Status == "running"
}
func erStop(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRunRecord, status, code string, now time.Time) error {
	if !erActive(row) {
		return nil
	}
	if e := documentScope(tx, s).Model(&types.CareerEvaluationRunCaseRecord{}).Where("run_id=? AND status='sending'", row.ID).Updates(map[string]any{"status": "unknown", "safe_code": code}).Error; e != nil {
		return e
	}
	if e := documentScope(tx, s).Model(&types.CareerEvaluationRunCaseRecord{}).Where("run_id=? AND status='pending'", row.ID).Updates(map[string]any{"status": "skipped", "safe_code": code}).Error; e != nil {
		return e
	}
	row.Status, row.SafeCode, row.UpdatedAt = status, code, now
	row.LeaseToken, row.LeaseUntil = nil, nil
	return tx.Save(row).Error
}
func erSettle(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRunRecord, recipient string) error {
	if !erActive(row) {
		return nil
	}
	now, e := projectionNow(tx)
	if e != nil {
		return e
	}
	if row.Status == "awaiting_consent" && !now.Before(row.ExpiresAt) || row.ConfirmedAt != nil && (row.DeadlineAt == nil || !now.Before(*row.DeadlineAt)) {
		return erStop(tx, s, row, "failed", "expired", now)
	}
	if e = erFresh(tx, s, row, recipient); e != nil {
		if projectionDenied(e) {
			return erStop(tx, s, row, "failed", "context_changed", now)
		}
		return e
	}
	return nil
}
func erView(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRunRecord) (*types.CareerEvaluationRun, error) {
	cases, e := erCases(tx, s, row.ID)
	if e != nil {
		return nil, e
	}
	if len(cases) != len(row.Disclosure.Cases) || erDigest(row.Disclosure) != row.PayloadDigest {
		return nil, types.ErrCareerConflict
	}
	ds, e := evaluationFind(tx, s, row.DatasetID)
	if e != nil {
		return nil, e
	}
	snapshot, e := evaluationRead(tx, s, ds, row.DatasetRevision)
	if e != nil {
		return nil, e
	}
	out := &types.CareerEvaluationRun{ID: row.ID, DatasetID: row.DatasetID, DatasetRevision: row.DatasetRevision, Status: row.Status, SafeCode: row.SafeCode, Disclosure: row.Disclosure, PayloadDigest: row.PayloadDigest, ExpiresAt: row.ExpiresAt, DeadlineAt: row.DeadlineAt, ConfirmedAt: row.ConfirmedAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, NativeStatus: row.NativeStatus, Native: row.Native, Cases: []types.CareerEvaluationRunCase{}}
	for i, c := range cases {
		if c.CaseID != row.Disclosure.Cases[i].CaseID || c.Position != i || c.RequestDigest != careeropenviking.SelectedRequestDigest(row.Disclosure.Cases[i].Request) {
			return nil, types.ErrCareerConflict
		}
		out.Cases = append(out.Cases, types.CareerEvaluationRunCase{CaseID: c.CaseID, Status: c.Status, SafeCode: c.SafeCode, DeliveryMayHaveOccurred: c.SendConsumedAt != nil, Hits: c.Hits, QueryElapsedMS: c.QueryElapsedMS})
	}
	if row.Native != nil && !erValidNative(row.Native, row.Disclosure) {
		return nil, types.ErrCareerConflict
	}
	out.NativeReport, e = erReport(&snapshot.CareerEvaluationDatasetSnapshot, row, cases, true)
	if e != nil {
		return nil, e
	}
	out.OpenVikingReport, e = erReport(&snapshot.CareerEvaluationDatasetSnapshot, row, cases, false)
	return out, e
}
func (r *careerEvaluationRunRepository) Issue(ctx context.Context, in types.CareerEvaluationRunIssue) (out *types.CareerEvaluationRun, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		available, e := r.available(tx)
		if e != nil {
			return e
		}
		if !available {
			return types.ErrCareerEvaluationRunUnavailable
		}
		d, e := erDisclosure(tx, s, in)
		if e != nil {
			return e
		}
		var count, bytes int64
		if e = documentScope(tx, s).Model(&types.CareerEvaluationRunRecord{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= 100 {
			return types.ErrCareerEvaluationLimit
		}
		if e = documentScope(tx, s).Table("career_evaluation_runs").Select("COALESCE(sum(octet_length(disclosure::text)),0)").Scan(&bytes).Error; e != nil {
			return e
		}
		if bytes+int64(len(d.Cases)*20000) > types.CareerEvaluationMaxOwnerBytes {
			return types.ErrCareerEvaluationLimit
		}
		member, e := careerActiveMembership(tx, s, true)
		if e != nil {
			return e
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		row := &types.CareerEvaluationRunRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, DatasetID: in.DatasetID, DatasetRevision: in.DatasetRevision, Disclosure: *d, PayloadDigest: erDigest(*d), MembershipID: member.MembershipID, MembershipUpdatedAt: member.MembershipUpdatedAt, UserUpdatedAt: member.UserUpdatedAt, Status: "awaiting_consent", NativeStatus: "pending", ExpiresAt: now.Add(5 * time.Minute), CreatedAt: now, UpdatedAt: now}
		if e = erFresh(tx, s, row, in.RecipientDigest); e != nil {
			return e
		}
		if e = tx.Create(row).Error; e != nil {
			return e
		}
		for i, c := range d.Cases {
			v := types.CareerEvaluationRunCaseRecord{ID: uuid.NewString(), RunID: row.ID, TenantID: s.TenantID, SubjectID: s.SubjectID, CaseID: c.CaseID, Position: i, ModelID: "openviking:" + in.RecipientDigest, RequestDigest: careeropenviking.SelectedRequestDigest(c.Request), Status: "pending", Hits: []types.CareerEvaluationRankedHit{}}
			if e = tx.Create(&v).Error; e != nil {
				return e
			}
		}
		out, e = erView(tx, s, row)
		return e
	})
	return
}
func (r *careerEvaluationRunRepository) Get(ctx context.Context, id string) (out *types.CareerEvaluationRun, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := erFind(tx, s, id)
		if e != nil {
			return e
		}
		if e = erSettle(tx, s, row, row.Disclosure.RecipientDigest); e != nil {
			return e
		}
		out, e = erView(tx, s, row)
		return e
	})
	return
}
func (r *careerEvaluationRunRepository) List(ctx context.Context, dataset string, limit, offset int) (out []types.CareerEvaluationRun, total int64, err error) {
	out = []types.CareerEvaluationRun{}
	if evaluationPage(limit, offset) != nil {
		return nil, 0, types.ErrCareerEvaluationInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if _, e := evaluationFind(tx, s, dataset); e != nil {
			return e
		}
		q := documentScope(tx, s).Model(&types.CareerEvaluationRunRecord{}).Where("dataset_id=?", dataset)
		if e := q.Count(&total).Error; e != nil {
			return e
		}
		var rows []types.CareerEvaluationRunRecord
		if e := q.Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&rows).Error; e != nil {
			return e
		}
		for i := range rows {
			row := &rows[i]
			if e := erSettle(tx, s, row, row.Disclosure.RecipientDigest); e != nil {
				return e
			}
			v, e := erView(tx, s, row)
			if e != nil {
				return e
			}
			out = append(out, *v)
		}
		return nil
	})
	return
}
func (r *careerEvaluationRunRepository) Confirm(ctx context.Context, in types.CareerEvaluationRunConfirm) (out *types.CareerEvaluationRun, fresh bool, err error) {
	if !structureID(in.ID) || !validExtractionDigest(in.RequestKey) || !validExtractionDigest(in.RecipientDigest) {
		return nil, false, types.ErrCareerEvaluationInvalid
	}
	fp := erDigest(struct{ ID string }{in.ID})
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var receipt careerEvaluationRunReceipt
		e := documentScope(tx, s).Where("request_key=?", in.RequestKey).Take(&receipt).Error
		if e == nil {
			if receipt.RunID == nil || receipt.Fingerprint == "" {
				return types.ErrCareerNotFound
			}
			if receipt.Fingerprint != fp || *receipt.RunID != in.ID {
				return types.ErrCareerConflict
			}
			row, e := erFind(tx, s, in.ID)
			if e != nil {
				return e
			}
			out, e = erView(tx, s, row)
			return e
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		row, e := erFind(tx, s, in.ID)
		if e != nil {
			return e
		}
		if e = erSettle(tx, s, row, in.RecipientDigest); e != nil {
			return e
		}
		if row.Status != "awaiting_consent" {
			return types.ErrCareerConflict
		}
		available, e := r.available(tx)
		if e != nil {
			return e
		}
		if !available {
			return types.ErrCareerEvaluationRunUnavailable
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		deadline := erDeadline(now, row.Disclosure, 30*time.Minute)
		if !now.Before(deadline) {
			return types.ErrCareerConflict
		}
		var n int64
		if e = documentScope(tx, s).Model(&careerEvaluationRunReceipt{}).Count(&n).Error; e != nil {
			return e
		}
		if n >= 10000 {
			return types.ErrCareerEvaluationLimit
		}
		row.Status, row.ConfirmedAt, row.DeadlineAt, row.UpdatedAt = "queued", &now, &deadline, now
		if e = tx.Save(row).Error; e != nil {
			return e
		}
		if e = tx.Create(&careerEvaluationRunReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, Fingerprint: fp, RunID: &row.ID}).Error; e != nil {
			return e
		}
		fresh = true
		out, e = erView(tx, s, row)
		return e
	})
	return
}
func (r *careerEvaluationRunRepository) Cancel(ctx context.Context, id string) (out *types.CareerEvaluationRun, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := erFind(tx, s, id)
		if e != nil {
			return e
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		if e = erStop(tx, s, row, "cancelled", "cancelled", now); e != nil {
			return e
		}
		out, e = erView(tx, s, row)
		return e
	})
	return
}
