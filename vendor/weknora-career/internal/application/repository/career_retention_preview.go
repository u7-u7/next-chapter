package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const retentionDueWhere = "((kind='resume' AND ?>0 AND updated_at+(? * interval '24 hours')<=?) OR (kind='job' AND ?>0 AND updated_at+(? * interval '24 hours')<=?))"

func retentionDue(tx *gorm.DB, s types.CareerScope, fields types.CareerRetentionFields, at time.Time, limit int) ([]types.CareerDocument, error) {
	rows := []types.CareerDocument{}
	err := documentScope(tx, s).Where(retentionDueWhere, fields.ResumeDays, fields.ResumeDays, at, fields.JobDays, fields.JobDays, at).Order("updated_at,id").Limit(limit).Find(&rows).Error
	return rows, err
}

func retentionBuildPreview(tx *gorm.DB, s types.CareerScope, row *careerRetentionPreviewRecord) (*types.CareerRetentionPreview, error) {
	docs, err := retentionDue(tx, s, types.CareerRetentionFields{ResumeDays: row.ResumeDays, JobDays: row.JobDays}, row.CreatedAt, types.CareerMaxDocuments+1)
	if err != nil {
		return nil, err
	}
	if len(docs) > types.CareerMaxDocuments {
		return nil, types.ErrCareerRetentionLimit
	}
	out := &types.CareerRetentionPreview{ID: row.ID, Scope: types.CareerRetentionScope, ExpectedRevision: row.ExpectedRevision, CareerRetentionFields: types.CareerRetentionFields{ResumeDays: row.ResumeDays, JobDays: row.JobDays}, Assets: []types.CareerRetentionAsset{}, CreatedAt: row.CreatedAt.UTC(), ExpiresAt: row.ExpiresAt.UTC()}
	graphDigests, itemCount := []string{}, 0
	for _, doc := range docs {
		target := types.CareerDeletionTarget{Kind: doc.Kind, ID: doc.ID, ExpectedRevision: doc.Revision, Operation: "delete"}
		graph, e := careerDeletionGraph(tx, s, target)
		if e != nil {
			return nil, e
		}
		itemCount += len(graph.Items)
		if itemCount > types.CareerDeletionMaxImpactItems {
			return nil, types.ErrCareerRetentionLimit
		}
		days := row.ResumeDays
		if doc.Kind == types.CareerJob {
			days = row.JobDays
		}
		asset := types.CareerRetentionAsset{Target: target, Title: doc.Title, LastUpdatedAt: doc.UpdatedAt.UTC(), DueAt: doc.UpdatedAt.UTC().Add(time.Duration(days) * 24 * time.Hour), ImpactCounts: graph.Counts, Items: graph.Items}
		for _, item := range graph.Items {
			asset.DeliveryMayHaveOccurred = asset.DeliveryMayHaveOccurred || item.DeliveryMayHaveOccurred
		}
		out.Assets = append(out.Assets, asset)
		graphDigests = append(graphDigests, graph.Digest)
	}
	// Graph digests bind internal runtime/body fingerprints that are deliberately
	// not exposed as preview items. Only this final digest is persisted.
	raw, err := json.Marshal(struct {
		Preview      *types.CareerRetentionPreview
		GraphDigests []string
	}{out, graphDigests})
	if err != nil {
		return nil, err
	}
	if len(raw) > types.CareerDeletionMaxPreviewBytes {
		return nil, types.ErrCareerRetentionLimit
	}
	out.Digest = structureDigest(string(raw))
	return out, nil
}

func retentionPurgeOwnerPreviews(tx *gorm.DB, s types.CareerScope) error {
	return tx.Exec("DELETE FROM career_retention_previews WHERE id IN (SELECT id FROM career_retention_previews WHERE tenant_id=? AND subject_id=? AND consumed_at IS NULL AND expires_at<=clock_timestamp() ORDER BY expires_at,id LIMIT 100 FOR UPDATE SKIP LOCKED)", s.TenantID, s.SubjectID).Error
}

func (r *careerRetentionRepository) Preview(ctx context.Context, in types.CareerRetentionSettingsWrite) (out *types.CareerRetentionPreview, err error) {
	if !retentionSettingsValid(in) {
		return nil, types.ErrCareerRetentionInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		policy, e := retentionPolicy(tx, s)
		if e != nil {
			return e
		}
		if policy.Revision != in.ExpectedRevision {
			return types.ErrCareerConflict
		}
		if e = retentionPurgeOwnerPreviews(tx, s); e != nil {
			return e
		}
		var consumed, live int64
		if e = documentScope(tx, s).Model(&careerRetentionPreviewRecord{}).Where("consumed_at IS NOT NULL").Count(&consumed).Error; e != nil {
			return e
		}
		if e = documentScope(tx, s).Model(&careerRetentionPreviewRecord{}).Where("consumed_at IS NULL AND expires_at>clock_timestamp()").Count(&live).Error; e != nil {
			return e
		}
		if consumed >= retentionReceiptLimit || live >= retentionPreviewLimit {
			return types.ErrCareerRetentionLimit
		}
		now, e := retentionNow(tx)
		if e != nil {
			return e
		}
		row := careerRetentionPreviewRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, Scope: types.CareerRetentionScope, ExpectedRevision: in.ExpectedRevision, ResumeDays: in.ResumeDays, JobDays: in.JobDays, CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
		out, e = retentionBuildPreview(tx, s, &row)
		if e != nil {
			return e
		}
		row.Digest = out.Digest
		return tx.Create(&row).Error
	})
	return
}

func retentionFindPreview(tx *gorm.DB, s types.CareerScope, id string) (*careerRetentionPreviewRecord, error) {
	var row careerRetentionPreviewRecord
	err := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&row).Error
	return &row, structureNotFound(err)
}

func retentionRebuildLivePreview(tx *gorm.DB, s types.CareerScope, row *careerRetentionPreviewRecord, policy *careerRetentionPolicyRecord) (*types.CareerRetentionPreview, error) {
	now, err := retentionNow(tx)
	if err != nil {
		return nil, err
	}
	if !now.Before(row.ExpiresAt) || policy.Revision != row.ExpectedRevision {
		return nil, types.ErrCareerRetentionPreviewStale
	}
	out, err := retentionBuildPreview(tx, s, row)
	if err != nil {
		return nil, err
	}
	if out.Digest != row.Digest {
		return nil, types.ErrCareerRetentionPreviewStale
	}
	return out, nil
}

func (r *careerRetentionRepository) GetPreview(ctx context.Context, id string) (out *types.CareerRetentionPreview, err error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		policy, e := retentionPolicy(tx, s)
		if e != nil {
			return e
		}
		row, e := retentionFindPreview(tx, s, id)
		if e != nil {
			return e
		}
		out, e = retentionRebuildLivePreview(tx, s, row, policy)
		return e
	})
	return
}

func (r *careerRetentionRepository) Confirm(ctx context.Context, id string, in types.CareerRetentionConfirm) (out *types.CareerRetentionConfirmation, err error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	if !in.ExplicitAutomaticCascadeConsent || !validExtractionDigest(in.ExpectedDigest) || !validExtractionDigest(in.RequestKey) {
		return nil, types.ErrCareerRetentionInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		policy, e := retentionPolicy(tx, s)
		if e != nil {
			return e
		}
		row, e := retentionFindPreview(tx, s, id)
		if e != nil {
			return e
		}
		if row.Digest != in.ExpectedDigest {
			return types.ErrCareerRetentionPreviewStale
		}
		if row.ConsumedAt != nil {
			if row.RequestKey == nil || *row.RequestKey != in.RequestKey || row.AppliedRevision == nil || !row.AutomaticCascadeConsent {
				return types.ErrCareerConflict
			}
			page, e := retentionPage(tx, s, policy)
			if e != nil {
				return e
			}
			out = &types.CareerRetentionConfirmation{AppliedRevision: *row.AppliedRevision, Page: *page}
			return nil
		}
		if !in.ActivationAllowed {
			return types.ErrCareerRetentionUnavailable
		}
		var count int64
		if e = documentScope(tx, s).Model(&careerRetentionPreviewRecord{}).Where("request_key=?", in.RequestKey).Count(&count).Error; e != nil {
			return e
		}
		if count > 0 {
			return types.ErrCareerConflict
		}
		if _, e = retentionRebuildLivePreview(tx, s, row, policy); e != nil {
			return e
		}
		if e = documentScope(tx, s).Model(&careerRetentionPreviewRecord{}).Where("consumed_at IS NOT NULL").Count(&count).Error; e != nil {
			return e
		}
		if count >= retentionReceiptLimit {
			return types.ErrCareerRetentionLimit
		}
		now, e := retentionNow(tx)
		if e != nil {
			return e
		}
		if !now.Before(row.ExpiresAt) {
			return types.ErrCareerRetentionPreviewStale
		}
		revision := policy.Revision + 1
		q := documentScope(tx, s).Model(&careerRetentionPreviewRecord{}).Where("id=? AND consumed_at IS NULL", id).Updates(map[string]any{"consumed_at": now, "request_key": in.RequestKey, "applied_revision": revision, "automatic_cascade_consent": true})
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		if e = retentionSavePolicy(tx, s, policy, types.CareerRetentionFields{ResumeDays: row.ResumeDays, JobDays: row.JobDays}, true, now); e != nil {
			return e
		}
		page, e := retentionPage(tx, s, policy)
		if e != nil {
			return e
		}
		out = &types.CareerRetentionConfirmation{AppliedRevision: revision, Page: *page}
		return nil
	})
	return
}
