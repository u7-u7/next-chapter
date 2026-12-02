package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const retentionPreviewLimit = 100
const retentionReceiptLimit = 4096

type careerRetentionRepository struct{ db *gorm.DB }

func NewCareerRetentionRepository(db *gorm.DB) interfaces.CareerRetentionRepository {
	return &careerRetentionRepository{db: db}
}

type careerRetentionPolicyRecord struct {
	TenantID       uint64 `gorm:"primaryKey"`
	SubjectID      string `gorm:"primaryKey"`
	Scope          string
	Revision       int64
	Enabled        bool
	ResumeDays     int
	JobDays        int
	CreatedAt      time.Time `gorm:"autoCreateTime:false"`
	UpdatedAt      time.Time `gorm:"autoUpdateTime:false"`
	DeletedSources int64
	LastRunAt      *time.Time
	LastSafeCode   string
	ScanCursor     string
}

func (careerRetentionPolicyRecord) TableName() string { return "career_retention_policies" }

type careerRetentionPreviewRecord struct {
	ID                      string
	TenantID                uint64
	SubjectID               string
	Scope                   string
	ExpectedRevision        int64
	ResumeDays              int
	JobDays                 int
	Digest                  string
	CreatedAt               time.Time `gorm:"autoCreateTime:false"`
	ExpiresAt               time.Time
	ConsumedAt              *time.Time
	RequestKey              *string
	AppliedRevision         *int64
	AutomaticCascadeConsent bool
}

func (careerRetentionPreviewRecord) TableName() string { return "career_retention_previews" }

type careerRetentionEventRecord struct {
	ID                      string
	TenantID                uint64
	SubjectID               string
	Kind                    string
	RootHash                string
	PolicyRevision          int64
	DeletedAt               time.Time
	ImpactCounts            types.CareerDeletionImpactCounts `gorm:"type:jsonb;serializer:json"`
	DeliveryMayHaveOccurred bool
}

func (careerRetentionEventRecord) TableName() string { return "career_retention_events" }

func retentionSafe(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	for _, safe := range []error{context.Canceled, context.DeadlineExceeded, types.ErrCareerForbidden, types.ErrCareerUnauthorized, types.ErrCareerNotFound, types.ErrCareerConflict, types.ErrCareerRetentionInvalid, types.ErrCareerRetentionUnavailable, types.ErrCareerRetentionPreviewStale, types.ErrCareerRetentionLimit} {
		if errors.Is(err, safe) {
			return safe
		}
	}
	if errors.Is(err, types.ErrCareerMemoryContextLimit) {
		return types.ErrCareerRetentionLimit
	}
	return types.ErrCareerRetentionUnavailable
}

func retentionSettingsValid(in types.CareerRetentionSettingsWrite) bool {
	return in.ExpectedRevision >= 0 && in.ResumeDays >= 0 && in.ResumeDays <= types.CareerRetentionMaxDays && in.JobDays >= 0 && in.JobDays <= types.CareerRetentionMaxDays
}

func retentionNow(tx *gorm.DB) (time.Time, error) {
	var now time.Time
	err := tx.Raw("SELECT clock_timestamp()").Scan(&now).Error
	return now.UTC(), err
}

func (r *careerRetentionRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	if ctx == nil {
		return types.ErrCareerForbidden
	}
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return err
	}
	if r == nil || r.db == nil {
		return types.ErrCareerRetentionUnavailable
	}
	if err := careerContextPostgres(r.db); err != nil {
		return types.ErrCareerRetentionUnavailable
	}
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return retentionSafe(bounded, (&careerMatchRepository{db: r.db}).transaction(bounded, fn))
}

func retentionPolicy(tx *gorm.DB, s types.CareerScope) (*careerRetentionPolicyRecord, error) {
	var row careerRetentionPolicyRecord
	err := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &careerRetentionPolicyRecord{}, nil
	}
	return &row, err
}

func retentionPage(tx *gorm.DB, s types.CareerScope, row *careerRetentionPolicyRecord) (*types.CareerRetentionPage, error) {
	out := &types.CareerRetentionPage{Scope: types.CareerRetentionScope, Policy: types.CareerRetentionPolicy{Revision: row.Revision, Enabled: row.Enabled, CareerRetentionFields: types.CareerRetentionFields{ResumeDays: row.ResumeDays, JobDays: row.JobDays}}, Progress: types.CareerRetentionProgress{DeletedSources: row.DeletedSources, LastRunAt: row.LastRunAt, LastSafeCode: row.LastSafeCode, Recent: []types.CareerRetentionEvent{}}}
	if row.LastRunAt != nil {
		last := row.LastRunAt.UTC()
		out.Progress.LastRunAt = &last
	}
	if row.Revision > 0 {
		created, updated := row.CreatedAt.UTC(), row.UpdatedAt.UTC()
		out.Policy.CreatedAt, out.Policy.UpdatedAt = &created, &updated
	}
	var events []careerRetentionEventRecord
	if err := documentScope(tx, s).Order("deleted_at DESC,id DESC").Limit(100).Find(&events).Error; err != nil {
		return nil, err
	}
	for _, event := range events {
		out.Progress.Recent = append(out.Progress.Recent, types.CareerRetentionEvent{ID: event.ID, Kind: event.Kind, RootHash: event.RootHash, PolicyRevision: event.PolicyRevision, DeletedAt: event.DeletedAt.UTC(), ImpactCounts: event.ImpactCounts, DeliveryMayHaveOccurred: event.DeliveryMayHaveOccurred})
	}
	if err := documentScope(tx, s).Table("career_native_purge_intents").Where("state='pending'").Count(&out.Progress.PendingNativeCleanup).Error; err != nil {
		return nil, err
	}
	var nativeCleanup bool
	if err := tx.Raw("SELECT to_regclass(format('%I.career_native_index_cleanup',current_schema())) IS NOT NULL").Scan(&nativeCleanup).Error; err != nil {
		return nil, err
	}
	if nativeCleanup {
		var count int64
		if err := tx.Table("career_native_index_cleanup").Where("owner_key=? AND state<>'verified_online'", structureDigest(fmt.Sprintf("%d\n%s", s.TenantID, s.SubjectID))).Count(&count).Error; err != nil {
			return nil, err
		}
		out.Progress.PendingNativeCleanup += count
	}
	if err := documentScope(tx, s).Table("career_memory_projections").Where("retired_at IS NOT NULL AND cleanup_state<>'verified'").Count(&out.Progress.PendingProjectionCleanup).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (r *careerRetentionRepository) Get(ctx context.Context) (out *types.CareerRetentionPage, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := retentionPolicy(tx, s)
		if e != nil {
			return e
		}
		out, e = retentionPage(tx, s, row)
		return e
	})
	return
}

func retentionSavePolicy(tx *gorm.DB, s types.CareerScope, row *careerRetentionPolicyRecord, fields types.CareerRetentionFields, enabled bool, now time.Time) error {
	if row.Revision == 0 {
		*row = careerRetentionPolicyRecord{TenantID: s.TenantID, SubjectID: s.SubjectID, Scope: types.CareerRetentionScope, Revision: 1, Enabled: enabled, ResumeDays: fields.ResumeDays, JobDays: fields.JobDays, CreatedAt: now, UpdatedAt: now}
		return tx.Create(row).Error
	}
	if now.Before(row.UpdatedAt) {
		now = row.UpdatedAt
	}
	result := documentScope(tx, s).Table("career_retention_policies").Where("revision=?", row.Revision).Updates(map[string]any{"revision": row.Revision + 1, "enabled": enabled, "resume_days": fields.ResumeDays, "job_days": fields.JobDays, "updated_at": now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return types.ErrCareerConflict
	}
	row.Revision++
	row.Enabled, row.ResumeDays, row.JobDays, row.UpdatedAt = enabled, fields.ResumeDays, fields.JobDays, now
	return nil
}

func (r *careerRetentionRepository) SetDisabled(ctx context.Context, in types.CareerRetentionSettingsWrite) (out *types.CareerRetentionPage, err error) {
	if !retentionSettingsValid(in) {
		return nil, types.ErrCareerRetentionInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := retentionPolicy(tx, s)
		if e != nil {
			return e
		}
		if row.Revision != in.ExpectedRevision {
			return types.ErrCareerConflict
		}
		now, e := retentionNow(tx)
		if e != nil {
			return e
		}
		if e = retentionSavePolicy(tx, s, row, in.CareerRetentionFields, false, now); e != nil {
			return e
		}
		out, e = retentionPage(tx, s, row)
		return e
	})
	return
}
