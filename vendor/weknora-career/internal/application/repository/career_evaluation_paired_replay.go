package repository

import (
	"context"
	"maps"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

type evaluatedModelPair struct {
	pairID  string
	modelID string
}

func evaluationAnswerPairs(report *types.CareerEvaluationObservationView) (map[string]evaluatedModelPair, bool) {
	pairs := make(map[string]evaluatedModelPair)
	hasManualAnswer := false
	for _, c := range report.Cases {
		if a := c.GeneratedAnswer; a != nil {
			pairs[c.CaseID] = evaluatedModelPair{pairID: a.PairID, modelID: a.ModelID}
		} else if c.Answer != "" || len(c.Citations) > 0 || c.ReportedLatencyMS != nil {
			hasManualAnswer = true
		}
	}
	return pairs, hasManualAnswer
}

func checkEvaluationPairedReplay(native, ov *types.CareerEvaluationObservationView) error {
	a, b := native.Retrieval, ov.Retrieval
	if a == nil || b == nil || a.Arm != "native" || b.Arm != "openviking" ||
		a.RunID != b.RunID || a.PayloadDigest != b.PayloadDigest ||
		native.K != ov.K || native.Report.AlgorithmVersion != ov.Report.AlgorithmVersion {
		return types.ErrCareerConflict
	}
	left, leftManual := evaluationAnswerPairs(native)
	right, rightManual := evaluationAnswerPairs(ov)
	if !maps.Equal(left, right) || (len(left) > 0 && (leftManual || rightManual)) {
		return types.ErrCareerConflict
	}
	return nil
}

func (r *careerEvaluationRepository) GetPairedReplay(ctx context.Context, id, nativeID, ovID string) (out *types.CareerEvaluationPairedReplayView, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := evaluationFind(tx, s, id)
		if e != nil {
			return e
		}
		nativeRecord, e := evaluationObservationRecord(tx, s, row.ID, nativeID)
		if e != nil {
			return e
		}
		ovRecord, e := evaluationObservationRecord(tx, s, row.ID, ovID)
		if e != nil {
			return e
		}
		if nativeRecord.DatasetRevision != ovRecord.DatasetRevision {
			return types.ErrCareerConflict
		}
		dataset, e := evaluationRead(tx, s, row, nativeRecord.DatasetRevision)
		if e != nil {
			return e
		}
		native, e := evaluationObservationView(tx, s, nativeRecord, dataset)
		if e != nil {
			return e
		}
		ov, e := evaluationObservationView(tx, s, ovRecord, dataset)
		if e != nil {
			return e
		}
		if e = checkEvaluationPairedReplay(native, ov); e != nil {
			return e
		}
		// The owner lock covers both historical observations and the original run,
		// so source or report deletion cannot split this authorization snapshot.
		runRow, e := evaluationRetrievalRun(tx, s, id, dataset.Revision, native.Retrieval.CareerEvaluationRetrievalRef)
		if e != nil {
			return e
		}
		run, e := erView(tx, s, runRow)
		if e != nil {
			return e
		}
		out = &types.CareerEvaluationPairedReplayView{Dataset: dataset, Run: run, Native: native, OpenViking: ov}
		return nil
	})
	return out, err
}
