package repository

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	domain "github.com/Tencent/WeKnora/internal/careerevaluation"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func evaluationRetrievalValid(ref types.CareerEvaluationRetrievalRef) bool {
	return structureID(ref.RunID) && (ref.Arm == "native" || ref.Arm == "openviking")
}

func evaluationRetrievalRun(tx *gorm.DB, s types.CareerScope, dataset string, revision int64, ref types.CareerEvaluationRetrievalRef) (*types.CareerEvaluationRunRecord, error) {
	if !evaluationRetrievalValid(ref) {
		return nil, types.ErrCareerEvaluationInvalid
	}
	row, e := erFind(tx, s, ref.RunID)
	if e != nil {
		return nil, e
	}
	if row.DatasetID != dataset || row.DatasetRevision != revision || row.ConfirmedAt == nil ||
		!slices.Contains([]string{"succeeded", "partial", "failed", "cancelled"}, row.Status) {
		return nil, types.ErrCareerConflict
	}
	return row, nil
}

func checkEvaluationRetrievalRanks(run *types.CareerEvaluationRun, content types.CareerEvaluationObservationContent, arm string) error {
	if run.Disclosure.K != content.K || len(run.Cases) != len(content.Cases) {
		return types.ErrCareerEvaluationInvalid
	}
	ranks := make(map[string][]types.CareerEvaluationRankedHit, len(run.Cases))
	if arm == "native" {
		if run.NativeStatus == "succeeded" && run.Native != nil {
			for _, c := range run.Native.Cases {
				ranks[c.CaseID] = c.Hits
			}
		}
	} else {
		for _, c := range run.Cases {
			if c.Status == "succeeded" {
				ranks[c.CaseID] = c.Hits
			}
		}
	}
	if len(ranks) == 0 {
		return types.ErrCareerEvaluationInvalid
	}
	for _, c := range content.Cases {
		hits, observed := ranks[c.CaseID]
		if !observed {
			if c.State != "not_observed" || c.Reason != "output_unavailable" {
				return types.ErrCareerEvaluationInvalid
			}
			continue
		}
		if c.State != "observed" || len(hits) != len(c.RetrievedEvidenceIDs) {
			return types.ErrCareerEvaluationInvalid
		}
		for i, hit := range hits {
			if hit.EvidenceID != c.RetrievedEvidenceIDs[i] {
				return types.ErrCareerEvaluationInvalid
			}
		}
	}
	return nil
}

func bindEvaluationRetrieval(tx *gorm.DB, s types.CareerScope, dataset string, in types.CareerEvaluationObservationCreate) (*types.CareerEvaluationRetrievalBinding, error) {
	if in.RetrievalRef == nil {
		return nil, nil
	}
	ref := *in.RetrievalRef
	row, e := evaluationRetrievalRun(tx, s, dataset, in.Content.DatasetRevision, ref)
	if e != nil {
		return nil, e
	}
	run, e := erView(tx, s, row)
	if e != nil {
		return nil, e
	}
	if e = checkEvaluationRetrievalRanks(run, in.Content, ref.Arm); e != nil {
		return nil, e
	}
	return &types.CareerEvaluationRetrievalBinding{CareerEvaluationRetrievalRef: ref, PayloadDigest: run.PayloadDigest}, nil
}

func evaluationObservationRecord(tx *gorm.DB, s types.CareerScope, datasetID, id string) (*types.CareerEvaluationObservationRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var stored types.CareerEvaluationObservationRecord
	if e := documentScope(tx, s).Where("id=? AND dataset_id=?", id, datasetID).Take(&stored).Error; e != nil {
		return nil, structureNotFound(e)
	}
	return &stored, nil
}

func evaluationObservation(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRecord, id string) (*types.CareerEvaluationObservationView, error) {
	stored, e := evaluationObservationRecord(tx, s, row.ID, id)
	if e != nil {
		return nil, e
	}
	source, e := evaluationRead(tx, s, row, stored.DatasetRevision)
	if e != nil {
		return nil, e
	}
	return evaluationObservationView(tx, s, stored, source)
}

func evaluationObservationView(tx *gorm.DB, s types.CareerScope, stored *types.CareerEvaluationObservationRecord, source *types.CareerEvaluationDatasetView) (*types.CareerEvaluationObservationView, error) {
	v := stored.Content
	raw, e := json.Marshal(v)
	if e != nil {
		return nil, types.ErrCareerConflict
	}
	if v.ID != stored.ID || v.DatasetID != source.ID || v.DatasetRevision != source.Revision || v.Origin != types.CareerEvaluationOrigin || v.ProviderVerification != "user_reported_unverified" || stored.ContentHash != structureDigest(string(raw)) {
		return nil, types.ErrCareerConflict
	}
	if v.Retrieval != nil {
		run, e := evaluationRetrievalRun(tx, s, source.ID, v.DatasetRevision, v.Retrieval.CareerEvaluationRetrievalRef)
		if e != nil {
			return nil, e
		}
		if run.PayloadDigest != v.Retrieval.PayloadDigest || erDigest(run.Disclosure) != run.PayloadDigest {
			return nil, types.ErrCareerConflict
		}
	}
	if e = verifyEvaluationGeneratedReviews(tx, s, &v); e != nil {
		return nil, e
	}
	// Preserve the immutable report; future algorithm changes must not silently recompute it.
	return &types.CareerEvaluationObservationView{CareerEvaluationObservation: v, SourceState: source.SourceState}, nil
}
func (r *careerEvaluationRepository) ImportObservation(ctx context.Context, id string, in types.CareerEvaluationObservationCreate) (out *types.CareerEvaluationObservationView, err error) {
	now := extractionNow(in.Now)
	in.Now = time.Time{}
	fp, e := evaluationFingerprint("import", id, "", in)
	if e != nil {
		return nil, e
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		rec, e := evaluationReceipt(tx, s, in.RequestKey, fp, "import")
		if e != nil {
			return e
		}
		if rec != nil {
			if rec.DatasetID == nil || rec.ObservationID == nil || rec.Deleted {
				return types.ErrCareerNotFound
			}
			row, e := evaluationFind(tx, s, *rec.DatasetID)
			if e != nil {
				return e
			}
			out, e = evaluationObservation(tx, s, row, *rec.ObservationID)
			return e
		}
		row, e := evaluationFind(tx, s, id)
		if e != nil {
			return e
		}
		if in.Content.DatasetRevision < 1 || in.Content.DatasetRevision > types.CareerEvaluationMaxRevisions {
			return types.ErrCareerEvaluationInvalid
		}
		snapshot, e := evaluationRead(tx, s, row, in.Content.DatasetRevision)
		if e != nil {
			return e
		}
		var n int64
		if e = documentScope(tx, s).Model(&types.CareerEvaluationObservationRecord{}).Where("dataset_id=?", id).Count(&n).Error; e != nil {
			return e
		}
		if n >= types.CareerEvaluationMaxObservations {
			return types.ErrCareerEvaluationLimit
		}
		binding, e := bindEvaluationRetrieval(tx, s, id, in)
		if e != nil {
			return e
		}
		content, e := materializeGeneratedReviews(tx, s, in)
		if e != nil {
			return e
		}
		report, e := domain.Compute(&snapshot.CareerEvaluationDatasetSnapshot, content)
		if e != nil {
			return e
		}
		value := types.CareerEvaluationObservation{ID: uuid.NewString(), DatasetID: id, Origin: types.CareerEvaluationOrigin, ProviderVerification: "user_reported_unverified", CareerEvaluationObservationContent: content, Report: *report, CreatedAt: now, Retrieval: binding}
		raw, e := json.Marshal(value)
		if e != nil {
			return types.ErrCareerEvaluationInvalid
		}
		if len(raw) > types.CareerEvaluationMaxSnapshotBytes {
			return types.ErrCareerEvaluationLimit
		}
		if e = evaluationCapacity(tx, s, int64(len(raw))); e != nil {
			return e
		}
		stored := types.CareerEvaluationObservationRecord{ID: value.ID, DatasetID: id, DatasetRevision: in.Content.DatasetRevision, TenantID: s.TenantID, SubjectID: s.SubjectID, Content: value, ContentHash: structureDigest(string(raw)), ByteSize: int64(len(raw)), CreatedAt: now}
		if e = tx.Create(&stored).Error; e != nil {
			return e
		}
		receipt := types.CareerEvaluationReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, Operation: "import", Fingerprint: fp, DatasetID: &row.ID, Revision: &stored.DatasetRevision, ObservationID: &stored.ID}
		if e = tx.Create(&receipt).Error; e != nil {
			return e
		}
		out, e = evaluationObservation(tx, s, row, value.ID)
		return e
	})
	return
}
func (r *careerEvaluationRepository) GetObservation(ctx context.Context, id, observation string) (out *types.CareerEvaluationObservationView, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := evaluationFind(tx, s, id)
		if e != nil {
			return e
		}
		out, e = evaluationObservation(tx, s, row, observation)
		return e
	})
	return
}
func (r *careerEvaluationRepository) ListObservations(ctx context.Context, id string, limit, offset int) (out []types.CareerEvaluationObservationSummary, total int64, err error) {
	if e := evaluationPage(limit, offset); e != nil {
		return nil, 0, e
	}
	out = []types.CareerEvaluationObservationSummary{}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := evaluationFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, _, e = evaluationSources(tx, s, row); e != nil {
			return e
		}
		q := documentScope(tx, s).Model(&types.CareerEvaluationObservationRecord{}).Where("dataset_id=?", id)
		if e = q.Count(&total).Error; e != nil {
			return e
		}
		var stored []types.CareerEvaluationObservationRecord
		if e = q.Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&stored).Error; e != nil {
			return e
		}
		for _, rec := range stored {
			v, e := evaluationObservation(tx, s, row, rec.ID)
			if e != nil {
				return e
			}
			out = append(out, types.CareerEvaluationObservationSummary{ID: v.ID, DatasetRevision: v.DatasetRevision, Origin: v.Origin, ProviderLabel: v.ProviderLabel, ProviderVerification: v.ProviderVerification, AlgorithmVersion: v.Report.AlgorithmVersion, K: v.K, CreatedAt: v.CreatedAt, Retrieval: v.Retrieval})
		}
		return nil
	})
	return
}
func evaluationObservationAbsent(tx *gorm.DB, s types.CareerScope, id, observation string) error {
	var n int64
	if e := documentScope(tx, s).Model(&types.CareerEvaluationObservationRecord{}).Where("id=? AND dataset_id=?", observation, id).Count(&n).Error; e != nil {
		return e
	}
	if n != 0 {
		return types.ErrCareerConflict
	}
	return nil
}
func (r *careerEvaluationRepository) DeleteObservation(ctx context.Context, id, observation string, in types.CareerEvaluationObservationDelete) error {
	fp, e := evaluationFingerprint("delete_observation", id, observation, in)
	if e != nil {
		return e
	}
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		rec, e := evaluationReceipt(tx, s, in.RequestKey, fp, "delete_observation")
		if e != nil {
			return e
		}
		if rec != nil {
			if !rec.Deleted {
				return types.ErrCareerConflict
			}
			return evaluationObservationAbsent(tx, s, id, observation)
		}
		if !structureID(observation) {
			return types.ErrCareerNotFound
		}
		if _, e = evaluationFind(tx, s, id); e != nil {
			return e
		}
		q := documentScope(tx, s).Where("id=? AND dataset_id=?", observation, id).Delete(&types.CareerEvaluationObservationRecord{})
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return types.ErrCareerNotFound
		}
		if e = evaluationObservationAbsent(tx, s, id, observation); e != nil {
			return e
		}
		return tx.Create(&types.CareerEvaluationReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, Operation: "delete_observation", Fingerprint: fp, Deleted: true}).Error
	})
}
