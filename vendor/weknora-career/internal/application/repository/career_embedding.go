package repository

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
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

type careerEmbeddingRepository struct{ db *gorm.DB }

func NewCareerEmbeddingRepository(db *gorm.DB) interfaces.CareerEmbeddingRepository {
	return &careerEmbeddingRepository{db}
}
func (r *careerEmbeddingRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	e := (&careerNativePrivateRepository{r.db}).owned(bounded, func(tx *gorm.DB, s types.CareerScope) error {
		if e := tx.Exec("SET LOCAL statement_timeout='8s';SET LOCAL lock_timeout='2s'").Error; e != nil {
			return e
		}
		return fn(tx, s)
	})
	if e != nil {
		return nativeIndexSafeError(bounded, e)
	}
	return nil
}
func embeddingAvailable(tx *gorm.DB) error {
	var available bool
	e := tx.Raw(`SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_attribute WHERE attrelid=to_regclass('career_private.embedding_vectors') AND attname='embedding' AND atttypid=to_regtype('public.vector') AND NOT attisdropped)
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_constraint WHERE conrelid=to_regclass('career_private.embedding_vectors') AND contype='f' AND confrelid=to_regclass('career_embedding_intents') AND convalidated)`).Scan(&available).Error
	if e != nil {
		return e
	}
	if !available {
		return types.ErrCareerNativeIndexUnavailable
	}
	return nil
}
func (r *careerEmbeddingRepository) Available(ctx context.Context) error {
	return r.owned(ctx, func(tx *gorm.DB, _ types.CareerScope) error { return embeddingAvailable(tx) })
}
func embeddingSource(tx *gorm.DB, s types.CareerScope, id string, generation int64) (*types.CareerNativeAuthorizedSource, []nativeIndexChunk, error) {
	v, e := nativeIndexAuthorized(tx, s, types.CareerNativeIndexPublish{PolicyID: id, Generation: generation})
	if e != nil {
		return nil, nil, e
	}
	all, e := nativeIndexOriginalChunks(*v)
	if e != nil {
		return nil, nil, e
	}
	chunks := make([]nativeIndexChunk, 0, len(all))
	// Whitespace-only ranges carry no semantic content. Keep every eligible
	// original range exact; never trim or renumber its Unicode provenance.
	for _, c := range all {
		if strings.TrimSpace(c.Content) != "" {
			chunks = append(chunks, c)
		}
	}
	if len(chunks) == 0 {
		return nil, nil, types.ErrCareerNativeInvalid
	}
	return v, chunks, nil
}
func embeddingPayload(chunks []nativeIndexChunk) ([]types.CareerEmbeddingText, string) {
	out := make([]types.CareerEmbeddingText, len(chunks))
	for i, c := range chunks {
		out[i] = types.CareerEmbeddingText{Start: c.SpanStart, End: c.SpanEnd, Text: c.Content}
	}
	raw, _ := json.Marshal(out)
	return out, structureDigest(string(raw))
}
func embeddingFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerEmbeddingIntent, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerEmbeddingIntent
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row, "id=?", id).Error; e != nil {
		return nil, structureNotFound(e)
	}
	return &row, nil
}
func embeddingRebuild(tx *gorm.DB, s types.CareerScope, row *types.CareerEmbeddingIntent) (*types.CareerNativeAuthorizedSource, []nativeIndexChunk, error) {
	v, chunks, e := embeddingSource(tx, s, row.PolicyID, row.Generation)
	if e != nil {
		return nil, nil, e
	}
	if len(chunks) != row.ChunkCount || utf8.RuneCountInString(v.Source.Text) != row.TextRunes || row.BatchOffset >= len(chunks) {
		return nil, nil, types.ErrCareerConflict
	}
	batch := chunks[row.BatchOffset:min(row.BatchOffset+row.BatchSize, len(chunks))]
	_, digest := embeddingPayload(batch)
	starts := make([]int, len(batch))
	for i, c := range batch {
		starts[i] = c.SpanStart
	}
	if digest != row.PayloadDigest || !reflect.DeepEqual(starts, row.SpanStarts) {
		return nil, nil, types.ErrCareerConflict
	}
	return v, batch, nil
}
func embeddingIntentView(tx *gorm.DB, s types.CareerScope, row *types.CareerEmbeddingIntent) (*types.CareerEmbeddingIntentView, error) {
	v, chunks, e := embeddingRebuild(tx, s, row)
	if e != nil {
		return nil, e
	}
	payload, _ := embeddingPayload(chunks)
	var prior bool
	if e = tx.Raw(`SELECT EXISTS(SELECT 1 FROM career_embedding_runs r JOIN career_embedding_intents i ON i.id=r.intent_id WHERE i.tenant_id=? AND i.subject_id=? AND i.policy_id=? AND i.batch_offset=? AND i.id<>?)`, s.TenantID, s.SubjectID, row.PolicyID, row.BatchOffset, row.ID).Scan(&prior).Error; e != nil {
		return nil, e
	}
	return &types.CareerEmbeddingIntentView{ID: row.ID, CareerEmbeddingIssue: types.CareerEmbeddingIssue{PolicyID: row.PolicyID, Generation: row.Generation, ModelID: row.ModelID, Offset: row.BatchOffset}, Provider: row.Provider, ModelName: row.ModelName, Destination: row.Destination, Dimensions: row.Dimensions, TotalChunks: row.ChunkCount, Source: v.Source.Basis, ExactPayload: payload, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt, Consumed: row.ConsumedAt != nil, RunID: row.RunID, PriorDeliveryMayHaveOccurred: prior}, nil
}
func (r *careerEmbeddingRepository) Issue(ctx context.Context, in types.CareerEmbeddingPrepare) (*types.CareerEmbeddingIntentView, error) {
	if !structureID(in.PolicyID) || in.Generation != 1 || !validExtractionDigest(in.ModelDigest) || !intentText(in.ModelID, 256) || !intentText(in.Provider, 256) || !intentText(in.ModelName, 256) || !intentDestination(in.Destination) || in.Dimensions < 1 || in.Dimensions > 4096 || in.BatchSize < 1 || in.BatchSize > 20 || in.Offset < 0 || in.Offset%in.BatchSize != 0 || in.MaxInputRunes < 1 {
		return nil, types.ErrCareerNativeInvalid
	}
	var out *types.CareerEmbeddingIntentView
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if e := embeddingAvailable(tx); e != nil {
			return e
		}
		credential, e := credentialRow(tx, s, in.ModelID)
		if e != nil {
			return e
		}
		if credential.Mode == "blocked" || types.CareerCredentialBindingFor(s, in.ModelID, credential.Revision, credential.Mode) != in.CredentialBinding {
			return types.ErrCareerConflict
		}
		v, chunks, e := embeddingSource(tx, s, in.PolicyID, in.Generation)
		if e != nil {
			return e
		}
		if in.Offset >= len(chunks) {
			return types.ErrCareerNativeInvalid
		}
		batch := chunks[in.Offset:min(in.Offset+in.BatchSize, len(chunks))]
		for _, c := range batch {
			if utf8.RuneCountInString(c.Content) > in.MaxInputRunes {
				return types.ErrCareerNativeInvalid
			}
		}
		if e = embeddingBatchAvailable(tx, s, in.PolicyID, in.ModelDigest, in.Offset, batch); e != nil {
			return e
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		if e = documentScope(tx, s).Where("consumed_at IS NULL AND expires_at<=?", now).Delete(&types.CareerEmbeddingIntent{}).Error; e != nil {
			return e
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerEmbeddingIntent{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= 1000 {
			return types.ErrCareerNativeLimit
		}
		_, digest := embeddingPayload(batch)
		starts := make([]int, len(batch))
		for i, c := range batch {
			starts[i] = c.SpanStart
		}
		row := types.CareerEmbeddingIntent{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, PolicyID: in.PolicyID, Generation: 1, ModelID: in.ModelID, ModelDigest: in.ModelDigest, PayloadDigest: digest, Provider: in.Provider, ModelName: in.ModelName, Destination: in.Destination, Dimensions: in.Dimensions, BatchSize: in.BatchSize, BatchOffset: in.Offset, ChunkCount: len(chunks), TextRunes: utf8.RuneCountInString(v.Source.Text), SpanStarts: starts, CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
		row.CredentialBinding, row.CredentialRevision = in.CredentialBinding, credential.Revision
		if e = tx.Create(&row).Error; e != nil {
			return e
		}
		out, e = embeddingIntentView(tx, s, &row)
		return e
	})
	return out, e
}
func embeddingBatchAvailable(tx *gorm.DB, s types.CareerScope, policy, digest string, offset int, batch []nativeIndexChunk) error {
	starts := make([]int, len(batch))
	for i, c := range batch {
		starts[i] = c.SpanStart
	}
	var count int64
	if e := tx.Table("career_private.embedding_vectors").Where("tenant_id=? AND subject_id=? AND policy_id=? AND model_digest=? AND span_start IN ?", s.TenantID, s.SubjectID, policy, digest, starts).Count(&count).Error; e != nil {
		return e
	}
	if count != 0 {
		return types.ErrCareerConflict
	}
	var busy bool
	if e := tx.Raw(`SELECT EXISTS(SELECT 1 FROM career_embedding_runs r JOIN career_embedding_intents i ON i.id=r.intent_id
 WHERE i.tenant_id=? AND i.subject_id=? AND i.policy_id=? AND i.model_digest=? AND i.batch_offset=? AND r.status='sending' AND r.deadline_at>clock_timestamp())`, s.TenantID, s.SubjectID, policy, digest, offset).Scan(&busy).Error; e != nil {
		return e
	}
	if busy {
		return types.ErrCareerConflict
	}
	return nil
}
func (r *careerEmbeddingRepository) Intent(ctx context.Context, id string) (*types.CareerEmbeddingIntentView, error) {
	var out *types.CareerEmbeddingIntentView
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := embeddingFind(tx, s, id)
		if e != nil {
			return e
		}
		out, e = embeddingIntentView(tx, s, row)
		return e
	})
	return out, e
}

func embeddingRunFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerEmbeddingRun, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerEmbeddingRun
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row, "id=?", id).Error; e != nil {
		return nil, structureNotFound(e)
	}
	return &row, nil
}
func embeddingRunView(tx *gorm.DB, s types.CareerScope, row *types.CareerEmbeddingRun) (*types.CareerEmbeddingRunView, error) {
	i, e := embeddingFind(tx, s, row.IntentID)
	if e != nil {
		return nil, e
	}
	if _, _, e = embeddingRebuild(tx, s, i); e != nil {
		return nil, e
	}
	var count int64
	if e = tx.Table("career_private.embedding_vectors").Where("tenant_id=? AND subject_id=? AND policy_id=? AND generation=? AND model_digest=?", s.TenantID, s.SubjectID, i.PolicyID, i.Generation, i.ModelDigest).Count(&count).Error; e != nil {
		return nil, e
	}
	return &types.CareerEmbeddingRunView{ID: row.ID, IntentID: row.IntentID, Status: row.Status, ErrorCode: row.ErrorCode, DeliveryMayHaveOccurred: true, IndexedChunks: int(count), TotalChunks: i.ChunkCount, SourceComplete: count == int64(i.ChunkCount)}, nil
}
func (r *careerEmbeddingRepository) Consume(ctx context.Context, id, digest, key string) (*types.CareerEmbeddingDispatch, error) {
	if !validExtractionDigest(digest) || !validExtractionDigest(key) {
		return nil, types.ErrCareerNativeInvalid
	}
	var out *types.CareerEmbeddingDispatch
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := embeddingFind(tx, s, id)
		if e != nil {
			return e
		}
		if row.ConsumedAt != nil {
			run, e := embeddingRunFind(tx, s, *row.RunID)
			if e != nil {
				return e
			}
			if run.RequestKey != key {
				return types.ErrCareerConflict
			}
			v, e := embeddingRunView(tx, s, run)
			if e != nil {
				return e
			}
			out = &types.CareerEmbeddingDispatch{Run: *v, Replayed: true}
			return nil
		}
		credential, e := credentialRow(tx, s, row.ModelID)
		if e != nil {
			return e
		}
		if credential.Mode == "blocked" || credential.Revision != row.CredentialRevision || types.CareerCredentialBindingFor(s, row.ModelID, credential.Revision, credential.Mode) != row.CredentialBinding {
			return types.ErrCareerConflict
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		if row.ModelDigest != digest || !now.Before(row.ExpiresAt) {
			return types.ErrCareerConflict
		}
		_, batch, e := embeddingRebuild(tx, s, row)
		if e != nil {
			return e
		}
		if e = embeddingBatchAvailable(tx, s, row.PolicyID, digest, row.BatchOffset, batch); e != nil {
			return e
		}
		if e = embeddingVectorCapacity(tx, s, len(batch)); e != nil {
			return e
		}
		run, e := embeddingStartRun(tx, s, row, key, now)
		if e != nil {
			return e
		}
		v, e := embeddingRunView(tx, s, run)
		if e != nil {
			return e
		}
		texts := make([]string, len(batch))
		for i, c := range batch {
			texts[i] = c.Content
		}
		out = &types.CareerEmbeddingDispatch{Run: *v, Texts: texts}
		return nil
	})
	return out, e
}

// Pending batches consume capacity too: a second admitted HTTP request must not
// overbook the owner while the first one is outside its DB transaction.
func embeddingVectorCapacity(tx *gorm.DB, s types.CareerScope, additional int) error {
	var count, pending int64
	if e := tx.Table("career_private.embedding_vectors").Where("tenant_id=? AND subject_id=?", s.TenantID, s.SubjectID).Count(&count).Error; e != nil {
		return e
	}
	if e := tx.Raw(`SELECT COALESCE(sum(jsonb_array_length(i.span_starts)),0) FROM career_embedding_runs r JOIN career_embedding_intents i ON i.id=r.intent_id WHERE i.tenant_id=? AND i.subject_id=? AND r.status='sending' AND r.deadline_at>clock_timestamp()`, s.TenantID, s.SubjectID).Scan(&pending).Error; e != nil {
		return e
	}
	if count+pending+int64(additional) > types.CareerNativeIndexMaxChunks {
		return types.ErrCareerNativeLimit
	}
	return nil
}
func embeddingStartRun(tx *gorm.DB, s types.CareerScope, row *types.CareerEmbeddingIntent, key string, now time.Time) (*types.CareerEmbeddingRun, error) {
	var used int64
	if e := documentScope(tx, s).Model(&types.CareerEmbeddingRun{}).Where("request_key=?", key).Count(&used).Error; e != nil {
		return nil, e
	}
	if used != 0 {
		return nil, types.ErrCareerConflict
	}
	runID := uuid.NewString()
	reason, e := careerAdmitModelRequest(tx, s, "embedding", runID, row.ModelID, false)
	if e != nil {
		return nil, e
	}
	if reason != "" {
		return nil, types.ErrCareerConflict
	}
	if e = tx.Model(row).Updates(map[string]any{"consumed_at": now, "run_id": runID}).Error; e != nil {
		return nil, e
	}
	run := &types.CareerEmbeddingRun{ID: runID, TenantID: s.TenantID, SubjectID: s.SubjectID, IntentID: row.ID, ModelID: row.ModelID, ModelDigest: row.ModelDigest, RequestKey: key, Status: "sending", SendConsumedAt: now, DeadlineAt: now.Add(90 * time.Second)}
	if e = tx.Create(run).Error; e != nil {
		return nil, e
	}
	return run, nil
}

func embeddingUnknown(tx *gorm.DB, row *types.CareerEmbeddingRun, code string) error {
	if row.Status != "sending" {
		return nil
	}
	if e := tx.Model(row).Updates(map[string]any{"status": "unknown", "error_code": code, "completed_at": gorm.Expr("clock_timestamp()")}).Error; e != nil {
		return e
	}
	row.Status, row.ErrorCode = "unknown", code
	return nil
}
func (r *careerEmbeddingRepository) Run(ctx context.Context, id string) (*types.CareerEmbeddingRunView, error) {
	var out *types.CareerEmbeddingRunView
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := embeddingRunFind(tx, s, id)
		if e != nil {
			return e
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		if row.Status == "sending" && !now.Before(row.DeadlineAt) {
			if e = embeddingUnknown(tx, row, "expired"); e != nil {
				return e
			}
		}
		out, e = embeddingRunView(tx, s, row)
		return e
	})
	return out, e
}
func (r *careerEmbeddingRepository) Fail(ctx context.Context, id, code string) (*types.CareerEmbeddingRunView, error) {
	if code != "provider_failed" && code != "cancelled" && code != "configuration_changed" && code != "invalid_output" {
		return nil, types.ErrCareerNativeInvalid
	}
	var out *types.CareerEmbeddingRunView
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := embeddingRunFind(tx, s, id)
		if e != nil {
			return e
		}
		if e = embeddingUnknown(tx, row, code); e != nil {
			return e
		}
		out, e = embeddingRunView(tx, s, row)
		return e
	})
	return out, e
}

func embeddingVectorsValid(v [][]float32, n, dimension int) bool {
	if len(v) != n {
		return false
	}
	for _, x := range v {
		if len(x) != dimension {
			return false
		}
		norm := 0.0
		for _, f := range x {
			z := float64(f)
			if math.IsNaN(z) || math.IsInf(z, 0) {
				return false
			}
			norm += z * z
		}
		if norm == 0 {
			return false
		}
	}
	return true
}
func (r *careerEmbeddingRepository) Complete(ctx context.Context, id, digest string, vectors [][]float32) (*types.CareerEmbeddingRunView, error) {
	var out *types.CareerEmbeddingRunView
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		run, e := embeddingRunFind(tx, s, id)
		if e != nil {
			return e
		}
		row, e := embeddingFind(tx, s, run.IntentID)
		if e != nil {
			return e
		}
		_, chunks, e := embeddingRebuild(tx, s, row)
		if e != nil {
			return e
		}
		if run.Status != "sending" {
			out, e = embeddingRunView(tx, s, run)
			return e
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		allowed, e := careerContinueModelRequest(tx, s, "embedding", run.ID)
		if e != nil {
			return e
		}
		if !allowed || digest != run.ModelDigest || !now.Before(run.DeadlineAt) {
			if e = embeddingUnknown(tx, run, "configuration_changed"); e != nil {
				return e
			}
			out, e = embeddingRunView(tx, s, run)
			return e
		}
		if !embeddingVectorsValid(vectors, len(chunks), row.Dimensions) {
			return types.ErrCareerNativeInvalid
		}
		for i, c := range chunks {
			e = tx.Exec(`INSERT INTO career_private.embedding_vectors(tenant_id,subject_id,policy_id,generation,model_digest,intent_id,dimensions,span_start,span_end,chunk_sha256,embedding)
 VALUES(?,?,?,?,?,?,?,?,?,?,?::public.vector)`, s.TenantID, s.SubjectID, row.PolicyID, row.Generation, row.ModelDigest, row.ID, row.Dimensions, c.SpanStart, c.SpanEnd, c.ChunkSHA256, pgvector.NewVector(vectors[i]).String()).Error
			if e != nil {
				return e
			}
		}
		if e = tx.Model(run).Updates(map[string]any{"status": "succeeded", "completed_at": now}).Error; e != nil {
			return e
		}
		run.Status = "succeeded"
		out, e = embeddingRunView(tx, s, run)
		return e
	})
	return out, e
}
