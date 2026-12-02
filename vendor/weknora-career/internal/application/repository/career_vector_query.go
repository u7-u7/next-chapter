package repository

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/pgvector/pgvector-go"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type careerVectorQueryRepository struct{ db *gorm.DB }

func NewCareerVectorQueryRepository(db *gorm.DB) interfaces.CareerVectorQueryRepository {
	return &careerVectorQueryRepository{db}
}
func (r *careerVectorQueryRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	return (&careerEmbeddingRepository{r.db}).owned(ctx, fn)
}
func vectorQueryAvailable(tx *gorm.DB) error {
	if e := embeddingAvailable(tx); e != nil {
		return e
	}
	var ready bool
	if e := tx.Raw(`SELECT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid=to_regclass('career_private.query_vectors') AND confrelid=to_regclass('career_vector_queries') AND contype='f' AND convalidated)`).Scan(&ready).Error; e != nil {
		return e
	}
	if !ready {
		return types.ErrCareerNativeIndexUnavailable
	}
	return nil
}
func (r *careerVectorQueryRepository) Available(ctx context.Context) error {
	return r.owned(ctx, func(tx *gorm.DB, _ types.CareerScope) error { return vectorQueryAvailable(tx) })
}
func vectorQueryInput(in types.CareerVectorQueryIssue) bool {
	if len(in.Selections) < 1 || len(in.Selections) > 20 || in.TopK < 1 || in.TopK > 20 || (in.Mode != "vector" && in.Mode != "hybrid") || !intentText(in.ModelID, 256) || strings.TrimSpace(in.Query) == "" || len(in.Query) > 4096 || !utf8.ValidString(in.Query) || strings.ContainsRune(in.Query, 0) {
		return false
	}
	seen := map[string]bool{}
	for _, s := range in.Selections {
		if !structureID(s.PolicyID) || s.Generation != 1 || seen[s.PolicyID] {
			return false
		}
		seen[s.PolicyID] = true
	}
	return true
}
func vectorQueryFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerVectorQuery, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerVectorQuery
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row, "id=?", id).Error; e != nil {
		return nil, structureNotFound(e)
	}
	return &row, nil
}
func vectorQuerySources(tx *gorm.DB, s types.CareerScope, row *types.CareerVectorQuery, complete bool) ([]types.CareerNativeAuthorizedSource, error) {
	var records []types.CareerVectorQuerySource
	if e := documentScope(tx, s).Where("query_id=?", row.ID).Order("policy_id").Find(&records).Error; e != nil {
		return nil, e
	}
	if len(records) != row.SourceCount {
		return nil, types.ErrCareerConflict
	}
	views := make([]types.CareerNativeAuthorizedSource, 0, len(records))
	for _, b := range records {
		v, e := nativeIndexAuthorized(tx, s, types.CareerNativeIndexPublish{PolicyID: b.PolicyID, Generation: b.Generation})
		if e != nil {
			return nil, e
		}
		views = append(views, *v)
	}
	if complete {
		if _, e := vectorSourceChunks(tx, s, views, row.ModelDigest, row.Dimensions); e != nil {
			return nil, e
		}
	}
	return views, nil
}
func vectorQueryView(tx *gorm.DB, s types.CareerScope, row *types.CareerVectorQuery) (*types.CareerVectorQueryView, error) {
	views, e := vectorQuerySources(tx, s, row, false)
	if e != nil {
		return nil, e
	}
	out := &types.CareerVectorQueryView{ID: row.ID, ModelID: row.ModelID, Provider: row.Provider, ModelName: row.ModelName, Destination: row.Destination, Dimensions: row.Dimensions, Query: row.QueryText, Mode: row.Mode, TopK: row.TopK, Selections: []types.CareerKnowledgeSearchSelection{}, Sources: []types.CareerStructureBasis{}, Status: row.Status, ErrorCode: row.ErrorCode, DeliveryMayHaveOccurred: row.SendConsumedAt != nil, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt}
	for _, v := range views {
		out.Selections = append(out.Selections, types.CareerKnowledgeSearchSelection{PolicyID: v.Policy.ID, Generation: v.Policy.Generation})
		out.Sources = append(out.Sources, v.Source.Basis)
	}
	return out, nil
}
func (r *careerVectorQueryRepository) Issue(ctx context.Context, in types.CareerVectorQueryPrepare) (*types.CareerVectorQueryView, error) {
	if !vectorQueryInput(in.CareerVectorQueryIssue) || !validExtractionDigest(in.ModelDigest) || in.Dimensions < 1 || in.Dimensions > 4096 || utf8.RuneCountInString(in.Query) > in.MaxInputRunes || !intentDestination(in.Destination) || !intentText(in.Provider, 256) || !intentText(in.ModelName, 256) {
		return nil, types.ErrCareerNativeInvalid
	}
	var out *types.CareerVectorQueryView
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if e := vectorQueryAvailable(tx); e != nil {
			return e
		}
		credential, e := credentialRow(tx, s, in.ModelID)
		if e != nil {
			return e
		}
		if credential.Mode == "blocked" || types.CareerCredentialBindingFor(s, in.ModelID, credential.Revision, credential.Mode) != in.CredentialBinding {
			return types.ErrCareerConflict
		}
		views := make([]types.CareerNativeAuthorizedSource, 0, len(in.Selections))
		selected := append([]types.CareerKnowledgeSearchSelection(nil), in.Selections...)
		sort.Slice(selected, func(i, j int) bool { return selected[i].PolicyID < selected[j].PolicyID })
		for _, b := range selected {
			v, e := nativeIndexAuthorized(tx, s, types.CareerNativeIndexPublish{PolicyID: b.PolicyID, Generation: b.Generation})
			if e != nil {
				return e
			}
			views = append(views, *v)
		}
		if _, e = vectorSourceChunks(tx, s, views, in.ModelDigest, in.Dimensions); e != nil {
			return e
		}
		if in.Mode == "hybrid" {
			if _, e = nativeIndexSearchCorpus(tx, s, views); e != nil {
				return e
			}
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		if e = documentScope(tx, s).Where("status='awaiting_consent' AND expires_at<=?", now).Delete(&types.CareerVectorQuery{}).Error; e != nil {
			return e
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerVectorQuery{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= 1000 {
			return types.ErrCareerNativeLimit
		}
		row := types.CareerVectorQuery{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, ModelID: in.ModelID, ModelDigest: in.ModelDigest, CredentialBinding: in.CredentialBinding, CredentialRevision: credential.Revision, Provider: in.Provider, ModelName: in.ModelName, Destination: in.Destination, QueryText: in.Query, Mode: in.Mode, TopK: in.TopK, Dimensions: in.Dimensions, SourceCount: len(selected), Status: "awaiting_consent", CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
		if e = tx.Create(&row).Error; e != nil {
			return e
		}
		for _, b := range selected {
			record := types.CareerVectorQuerySource{QueryID: row.ID, TenantID: s.TenantID, SubjectID: s.SubjectID, PolicyID: b.PolicyID, Generation: b.Generation}
			if e = tx.Create(&record).Error; e != nil {
				return e
			}
		}
		out, e = vectorQueryView(tx, s, &row)
		return e
	})
	return out, e
}
func vectorQueryUnknown(tx *gorm.DB, row *types.CareerVectorQuery, code string) error {
	if row.Status != "sending" {
		return nil
	}
	if e := tx.Model(row).Updates(map[string]any{"status": "unknown", "error_code": code, "completed_at": gorm.Expr("clock_timestamp()")}).Error; e != nil {
		return e
	}
	row.Status, row.ErrorCode = "unknown", code
	return nil
}
func (r *careerVectorQueryRepository) View(ctx context.Context, id string) (*types.CareerVectorQueryView, error) {
	var out *types.CareerVectorQueryView
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := vectorQueryFind(tx, s, id)
		if e != nil {
			return e
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		if row.Status == "sending" && row.DeadlineAt != nil && !now.Before(*row.DeadlineAt) {
			if e = vectorQueryUnknown(tx, row, "expired"); e != nil {
				return e
			}
		}
		out, e = vectorQueryView(tx, s, row)
		return e
	})
	return out, e
}
func (r *careerVectorQueryRepository) Recent(ctx context.Context) ([]types.CareerVectorQueryView, error) {
	out := []types.CareerVectorQueryView{}
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var rows []types.CareerVectorQuery
		if e := documentScope(tx, s).Order("created_at DESC,id").Limit(20).Find(&rows).Error; e != nil {
			return e
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		for i := range rows {
			row := &rows[i]
			if row.Status == "sending" && row.DeadlineAt != nil && !now.Before(*row.DeadlineAt) {
				if e = vectorQueryUnknown(tx, row, "expired"); e != nil {
					return e
				}
			}
			v, e := vectorQueryView(tx, s, row)
			if e != nil {
				return e
			}
			out = append(out, *v)
		}
		return nil
	})
	return out, e
}
func (r *careerVectorQueryRepository) Consume(ctx context.Context, id, digest, key string) (*types.CareerVectorQueryDispatch, error) {
	if !validExtractionDigest(digest) || !validExtractionDigest(key) {
		return nil, types.ErrCareerNativeInvalid
	}
	var out *types.CareerVectorQueryDispatch
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := vectorQueryFind(tx, s, id)
		if e != nil {
			return e
		}
		if row.Status != "awaiting_consent" {
			v, e := vectorQueryView(tx, s, row)
			if e != nil {
				return e
			}
			out = &types.CareerVectorQueryDispatch{View: *v, Replayed: true}
			return nil
		}
		if e = vectorQueryAvailable(tx); e != nil {
			return e
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		if digest != row.ModelDigest || !now.Before(row.ExpiresAt) {
			return types.ErrCareerConflict
		}
		c, e := credentialRow(tx, s, row.ModelID)
		if e != nil {
			return e
		}
		if c.Mode == "blocked" || c.Revision != row.CredentialRevision || types.CareerCredentialBindingFor(s, row.ModelID, c.Revision, c.Mode) != row.CredentialBinding {
			return types.ErrCareerConflict
		}
		views, e := vectorQuerySources(tx, s, row, true)
		if e != nil {
			return e
		}
		if row.Mode == "hybrid" {
			if _, e = nativeIndexSearchCorpus(tx, s, views); e != nil {
				return e
			}
		}
		var used int64
		if e = documentScope(tx, s).Model(&types.CareerVectorQuery{}).Where("request_key=?", key).Count(&used).Error; e != nil {
			return e
		}
		if used != 0 {
			return types.ErrCareerConflict
		}
		reason, e := careerAdmitModelRequest(tx, s, "embedding", row.ID, row.ModelID, false)
		if e != nil {
			return e
		}
		if reason != "" {
			return types.ErrCareerConflict
		}
		if e = tx.Model(row).Updates(map[string]any{"status": "sending", "send_consumed_at": now, "deadline_at": now.Add(90 * time.Second), "request_key": key}).Error; e != nil {
			return e
		}
		row.Status = "sending"
		row.SendConsumedAt = &now
		v, e := vectorQueryView(tx, s, row)
		if e != nil {
			return e
		}
		out = &types.CareerVectorQueryDispatch{View: *v, Text: row.QueryText}
		return nil
	})
	return out, e
}
func (r *careerVectorQueryRepository) Fail(ctx context.Context, id, code string) error {
	if code != "provider_failed" && code != "cancelled" && code != "configuration_changed" && code != "invalid_output" {
		return types.ErrCareerNativeInvalid
	}
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := vectorQueryFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, e = vectorQuerySources(tx, s, row, false); e != nil {
			return e
		}
		return vectorQueryUnknown(tx, row, code)
	})
}
func (r *careerVectorQueryRepository) Complete(ctx context.Context, id, digest string, vector []float32) error {
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := vectorQueryFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, e = vectorQuerySources(tx, s, row, true); e != nil {
			return e
		}
		if row.Status != "sending" {
			return nil
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		allowed, e := careerContinueModelRequest(tx, s, "embedding", row.ID)
		if e != nil {
			return e
		}
		if !allowed || digest != row.ModelDigest || row.DeadlineAt == nil || !now.Before(*row.DeadlineAt) {
			return vectorQueryUnknown(tx, row, "configuration_changed")
		}
		if !embeddingVectorsValid([][]float32{vector}, 1, row.Dimensions) {
			return types.ErrCareerNativeInvalid
		}
		if e = tx.Exec(`INSERT INTO career_private.query_vectors(query_id,tenant_id,subject_id,model_digest,dimensions,embedding) VALUES(?,?,?,?,?,?::public.vector)`, row.ID, s.TenantID, s.SubjectID, row.ModelDigest, row.Dimensions, pgvector.NewVector(vector).String()).Error; e != nil {
			return e
		}
		if e = tx.Model(row).Updates(map[string]any{"status": "succeeded", "completed_at": now}).Error; e != nil {
			return e
		}
		_, e = vectorQuerySources(tx, s, row, true)
		return e
	})
}
