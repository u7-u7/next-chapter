package repository

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func diagnosisReview(tx *gorm.DB, r *types.CareerDiagnosisRecord, revision int) (*types.CareerDiagnosisReview, error) {
	if revision == 0 {
		revision = r.ReviewRevision
	}
	out := &types.CareerDiagnosisReview{ReportID: r.ID, Revision: revision, Decisions: []types.CareerDiagnosisDecision{}}
	if revision == 0 {
		return out, nil
	}
	if revision < 1 || revision > r.ReviewRevision {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerDiagnosisReviewRecord
	e := documentScope(tx, diagnosisScope(r)).Take(&row, "report_id=? AND revision=?", r.ID, revision).Error
	if e != nil {
		return nil, structureNotFound(e)
	}
	out.Decisions = row.Decisions
	out.CreatedAt = row.CreatedAt
	return out, nil
}
func (r *careerDiagnosisRepository) GetReview(ctx context.Context, id string, revision int) (out *types.CareerDiagnosisReview, e error) {
	e = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		v, e := diagnosisFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, e = diagnosisRecordSource(tx, v); e != nil {
			return e
		}
		out, e = diagnosisReview(tx, v, revision)
		return e
	})
	return
}
func (r *careerDiagnosisRepository) Review(ctx context.Context, id string, in types.CareerDiagnosisReviewWrite) (out *types.CareerDiagnosisReview, e error) {
	if in.Decisions == nil || len(in.Decisions) > 1000 || in.ExpectedRevision < 0 || in.ExpectedRevision >= 50 {
		return nil, types.ErrCareerDiagnosisInvalid
	}
	e = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		v, e := diagnosisFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, e = diagnosisRecordSource(tx, v); e != nil {
			return e
		}
		if v.ReviewRevision != in.ExpectedRevision {
			return types.ErrCareerConflict
		}
		prior, e := diagnosisReview(tx, v, 0)
		if e != nil {
			return e
		}
		calls, e := diagnosisCalls(tx, v)
		if e != nil {
			return e
		}
		allowed := map[string]bool{}
		for _, f := range diagnosisResults(calls) {
			allowed[f.ID] = true
		}
		decisions := map[string]string{}
		for _, d := range prior.Decisions {
			decisions[d.FindingID] = d.Status
		}
		seen := map[string]bool{}
		for _, d := range in.Decisions {
			if !allowed[d.FindingID] || seen[d.FindingID] || (d.Status != "pending" && d.Status != "accepted" && d.Status != "dismissed") {
				return types.ErrCareerDiagnosisInvalid
			}
			seen[d.FindingID] = true
			decisions[d.FindingID] = d.Status
		}
		merged := []types.CareerDiagnosisDecision{}
		for id, state := range decisions {
			merged = append(merged, types.CareerDiagnosisDecision{FindingID: id, Status: state})
		}
		sort.Slice(merged, func(i, j int) bool { return merged[i].FindingID < merged[j].FindingID })
		raw, e := json.Marshal(merged)
		if e != nil {
			return e
		}
		if e = diagnosisCapacity(tx, s, int64(len(raw))); e != nil {
			return e
		}
		at, e := diagnosisNow(tx)
		if e != nil {
			return e
		}
		row := types.CareerDiagnosisReviewRecord{ReportID: v.ID, Revision: v.ReviewRevision + 1, TenantID: s.TenantID, SubjectID: s.SubjectID, Decisions: merged, CreatedAt: at}
		if e = tx.Create(&row).Error; e != nil {
			return e
		}
		v.ReviewRevision++
		if e = diagnosisReportSave(tx, v, at); e != nil {
			return e
		}
		out = &types.CareerDiagnosisReview{ReportID: v.ID, Revision: row.Revision, Decisions: merged, CreatedAt: at}
		return nil
	})
	return
}
