package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type careerDocumentRepository struct{ db *gorm.DB }

func NewCareerDocumentRepository(db *gorm.DB) interfaces.CareerDocumentRepository {
	return &careerDocumentRepository{db: db}
}
func (r *careerDocumentRepository) dbFor(ctx context.Context) (*gorm.DB, types.CareerScope, error) {
	scope, err := types.CareerScopeFromContext(ctx)
	if err != nil {
		return nil, scope, err
	}
	if r.db == nil {
		return nil, scope, errors.New("career source storage unavailable")
	}
	db := r.db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx)
	if _, err := careerActiveMembership(db, scope, false); err != nil {
		return nil, scope, err
	}
	return db, scope, nil
}
func documentScope(db *gorm.DB, scope types.CareerScope) *gorm.DB {
	return db.Where("tenant_id = ? AND subject_id = ?", scope.TenantID, scope.SubjectID)
}
func documentFind(db *gorm.DB, scope types.CareerScope, kind, id string, lock bool) (*types.CareerDocument, error) {
	var doc types.CareerDocument
	q := documentScope(db, scope).Where("id = ? AND kind = ?", id, kind)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.Take(&doc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, types.ErrCareerNotFound
		}
		return nil, err
	}
	doc.CreatedAt = doc.CreatedAt.UTC()
	doc.UpdatedAt = doc.UpdatedAt.UTC()
	return &doc, nil
}
func (r *careerDocumentRepository) List(ctx context.Context, kind string, limit, offset int) ([]*types.CareerDocument, int64, error) {
	db, scope, err := r.dbFor(ctx)
	if err != nil {
		return nil, 0, err
	}
	if (kind != types.CareerResume && kind != types.CareerJob) || limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return nil, 0, errors.New("invalid career source query")
	}
	var total int64
	if err = documentScope(db, scope).Model(&types.CareerDocument{}).Where("kind = ?", kind).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]*types.CareerDocument, 0)
	err = documentScope(db, scope).Where("kind = ?", kind).Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&rows).Error
	for _, row := range rows {
		if e := access.RequireCareerSourceOwner(ctx, row.TenantID, row.SubjectID); e != nil {
			return nil, 0, e
		}
		row.CreatedAt = row.CreatedAt.UTC()
		row.UpdatedAt = row.UpdatedAt.UTC()
	}
	return rows, total, err
}
func (r *careerDocumentRepository) Get(ctx context.Context, kind, id string) (*types.CareerDocumentDetail, error) {
	db, scope, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	doc, err := documentFind(db, scope, kind, id, false)
	if err != nil {
		return nil, err
	}
	if err = access.RequireCareerSourceOwner(ctx, doc.TenantID, doc.SubjectID); err != nil {
		return nil, err
	}
	versions := make([]*types.CareerDocumentVersion, 0)
	if err = documentScope(db, scope).Where("document_id = ?", id).Order("version_number DESC").Find(&versions).Error; err != nil {
		return nil, err
	}
	for _, v := range versions {
		if err = access.RequireCareerSourceOwner(ctx, v.TenantID, v.SubjectID); err != nil {
			return nil, err
		}
		v.CreatedAt = v.CreatedAt.UTC()
	}
	return &types.CareerDocumentDetail{Document: doc, Versions: versions}, nil
}
func (r *careerDocumentRepository) Write(ctx context.Context, input types.CareerSourceWrite) (*types.CareerDocumentMutation, error) {
	db, scope, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	if (input.Kind != types.CareerResume && input.Kind != types.CareerJob) || len(input.Content) == 0 || len(input.Content) > types.CareerMaxSourceBytes || len(input.RequestKey) != 64 || len(input.Fingerprint) != 64 {
		return nil, errors.New("invalid career source command")
	}
	var result *types.CareerDocumentMutation
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := lockCareerSourceOwner(tx, scope); err != nil {
			return err
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		docID := input.DocumentID
		if docID == "" {
			docID = uuid.NewString()
		}
		versionID := uuid.NewString()
		receipt := types.CareerDocumentReceipt{TenantID: scope.TenantID, SubjectID: scope.SubjectID, RequestKey: input.RequestKey, Fingerprint: input.Fingerprint, DocumentID: &docID, VersionID: &versionID, CreatedAt: now}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&receipt)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var previous types.CareerDocumentReceipt
			if e := documentScope(tx, scope).Where("request_key = ?", input.RequestKey).Take(&previous).Error; e != nil {
				return e
			}
			if previous.Deleted || previous.DocumentID == nil || previous.VersionID == nil {
				return types.ErrCareerNotFound
			}
			if previous.Fingerprint != input.Fingerprint {
				return types.ErrCareerConflict
			}
			doc, e := documentFind(tx, scope, input.Kind, *previous.DocumentID, false)
			if e != nil {
				return e
			}
			var version types.CareerDocumentVersion
			if e = documentScope(tx, scope).Where("id = ? AND document_id = ?", *previous.VersionID, doc.ID).Take(&version).Error; e != nil {
				if errors.Is(e, gorm.ErrRecordNotFound) {
					return types.ErrCareerNotFound
				}
				return e
			}
			if e = access.RequireCareerSourceOwner(ctx, version.TenantID, version.SubjectID); e != nil {
				return e
			}
			version.CreatedAt = version.CreatedAt.UTC()
			result = &types.CareerDocumentMutation{Document: doc, Version: &version, Replayed: true}
			return nil
		}
		var doc *types.CareerDocument
		if input.DocumentID == "" {
			if e := checkCareerSourceQuota(tx, scope, true, int64(len(input.Content))); e != nil {
				return e
			}
			if input.ExpectedRevision != 0 {
				return types.ErrCareerConflict
			}
			doc = &types.CareerDocument{ID: docID, TenantID: scope.TenantID, SubjectID: scope.SubjectID, Kind: input.Kind, Title: input.Title, Company: input.Company, Location: input.Location, Revision: 1, CurrentVersionID: versionID, VersionCount: 1, CreatedAt: now, UpdatedAt: now}
			if e := tx.Create(doc).Error; e != nil {
				return e
			}
		} else {
			var e error
			doc, e = documentFind(tx, scope, input.Kind, input.DocumentID, true)
			if e != nil {
				return e
			}
			if e = access.RequireCareerSourceOwner(ctx, doc.TenantID, doc.SubjectID); e != nil {
				return e
			}
			if doc.VersionCount >= types.CareerMaxDocumentVersions {
				return types.ErrCareerSourceLimit
			}
			if doc.Revision != input.ExpectedRevision {
				return types.ErrCareerConflict
			}
			if e := checkCareerSourceQuota(tx, scope, false, int64(len(input.Content))); e != nil {
				return e
			}
			update := documentScope(tx, scope).Model(&types.CareerDocument{}).Where("id = ? AND kind = ? AND revision = ?", doc.ID, input.Kind, input.ExpectedRevision).Updates(map[string]any{"title": input.Title, "company": input.Company, "location": input.Location, "revision": doc.Revision + 1, "version_count": doc.VersionCount + 1, "current_version_id": versionID, "updated_at": now})
			if update.Error != nil {
				return update.Error
			}
			if update.RowsAffected != 1 {
				return types.ErrCareerConflict
			}
			doc.Title = input.Title
			doc.Company = input.Company
			doc.Location = input.Location
			doc.Revision++
			doc.VersionCount++
			doc.CurrentVersionID = versionID
			doc.UpdatedAt = now
		}
		version := &types.CareerDocumentVersion{ID: versionID, DocumentID: doc.ID, TenantID: scope.TenantID, SubjectID: scope.SubjectID, VersionNumber: doc.VersionCount, Title: input.Title, Company: input.Company, Location: input.Location, SourceKind: input.SourceKind, FileName: input.FileName, MediaType: input.MediaType, ByteSize: int64(len(input.Content)), SHA256: input.SHA256, ExtractionStatus: "not_started", CreatedAt: now}
		if input.SourceKind == "manual" {
			text := string(input.Content)
			version.ExtractedText = &text
			version.ExtractionStatus = "provided"
		}
		if e := tx.Create(version).Error; e != nil {
			return e
		}
		blob := types.CareerSourceBlob{VersionID: version.ID, DocumentID: doc.ID, TenantID: scope.TenantID, SubjectID: scope.SubjectID, Content: input.Content}
		if e := tx.Create(&blob).Error; e != nil {
			return e
		}
		result = &types.CareerDocumentMutation{Document: doc, Version: version}
		return nil
	})
	return result, err
}
func (r *careerDocumentRepository) Download(ctx context.Context, id, versionID string) (*types.CareerDocumentVersion, []byte, error) {
	return r.DownloadForKind(ctx, types.CareerResume, id, versionID)
}
func (r *careerDocumentRepository) DownloadForKind(ctx context.Context, kind, id, versionID string) (*types.CareerDocumentVersion, []byte, error) {
	if kind != types.CareerResume && kind != types.CareerJob {
		return nil, nil, types.ErrCareerNotFound
	}
	db, scope, err := r.dbFor(ctx)
	if err != nil {
		return nil, nil, err
	}
	doc, err := documentFind(db, scope, kind, id, false)
	if err != nil {
		return nil, nil, err
	}
	if err = access.RequireCareerSourceOwner(ctx, doc.TenantID, doc.SubjectID); err != nil {
		return nil, nil, err
	}
	var version types.CareerDocumentVersion
	if err = documentScope(db, scope).Where("id = ? AND document_id = ?", versionID, id).Take(&version).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = types.ErrCareerNotFound
		}
		return nil, nil, err
	}
	if err = access.RequireCareerSourceOwner(ctx, version.TenantID, version.SubjectID); err != nil {
		return nil, nil, err
	}
	if version.SourceKind != "file" {
		return nil, nil, types.ErrCareerNotFound
	}
	var blob types.CareerSourceBlob
	if err = documentScope(db, scope).Where("version_id = ? AND document_id = ?", versionID, id).Take(&blob).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = types.ErrCareerNotFound
		}
		return nil, nil, err
	}
	if err = access.RequireCareerSourceOwner(ctx, blob.TenantID, blob.SubjectID); err != nil {
		return nil, nil, err
	}
	version.CreatedAt = version.CreatedAt.UTC()
	return &version, blob.Content, nil
}
func (r *careerDocumentRepository) Delete(ctx context.Context, kind, id string, expected int64) error {
	db, scope, err := r.dbFor(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := lockCareerSourceOwner(tx, scope); err != nil {
			return err
		}
		doc, err := documentFind(tx, scope, kind, id, true)
		if err != nil {
			return err
		}
		if err = access.RequireCareerSourceOwner(ctx, doc.TenantID, doc.SubjectID); err != nil {
			return err
		}
		if expected < 1 || doc.Revision != expected {
			return types.ErrCareerConflict
		}
		if err = careerRequireLegacyDeletionConsent(tx, scope, types.CareerDeletionTarget{Kind: kind, ID: id, ExpectedRevision: expected, Operation: "delete"}); err != nil {
			return err
		}
		// Explicit removal also supports test schemas without FKs; PG FKs enforce scope consistency.
		if err = documentScope(tx, scope).Where("document_id = ?", id).Delete(&types.CareerSourceBlob{}).Error; err != nil {
			return err
		}
		if err = documentScope(tx, scope).Where("document_id = ?", id).Delete(&types.CareerDocumentVersion{}).Error; err != nil {
			return err
		}
		if err = documentScope(tx, scope).Model(&types.CareerDocumentReceipt{}).Where("document_id = ?", id).Updates(map[string]any{"document_id": nil, "version_id": nil, "fingerprint": "", "deleted": true}).Error; err != nil {
			return err
		}
		res := documentScope(tx, scope).Where("id = ? AND kind = ? AND revision = ?", id, kind, expected).Delete(&types.CareerDocument{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		return nil
	})
}

func lockCareerSourceOwner(tx *gorm.DB, scope types.CareerScope) error {
	row := types.CareerSourceQuota{TenantID: scope.TenantID, SubjectID: scope.SubjectID}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return err
	}
	return documentScope(tx, scope).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error
}
func checkCareerSourceQuota(tx *gorm.DB, scope types.CareerScope, creating bool, adding int64) error {
	if creating {
		var count int64
		if err := documentScope(tx, scope).Model(&types.CareerDocument{}).Count(&count).Error; err != nil {
			return err
		}
		if count >= types.CareerMaxDocuments {
			return types.ErrCareerSourceLimit
		}
	}
	var used int64
	if err := documentScope(tx, scope).Model(&types.CareerDocumentVersion{}).Select("COALESCE(SUM(byte_size),0)").Scan(&used).Error; err != nil {
		return err
	}
	if used > types.CareerMaxStoredSourceBytes-adding {
		return types.ErrCareerSourceLimit
	}
	return nil
}
