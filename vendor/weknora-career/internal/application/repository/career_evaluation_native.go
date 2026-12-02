package repository

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository/retriever/postgres"
	"github.com/Tencent/WeKnora/internal/careermemory"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Only the already-owned runner transaction invokes this helper. It commits no
// index/text and must propagate any error to its outer transaction's rollback.
func evaluationNativeBatch(tx *gorm.DB, s types.CareerScope, datasetID string, revision int64, purpose string, k int) (out *types.CareerEvaluationNativeBatch, err error) {
	if tx == nil || tx.Statement == nil || tx.Statement.Context == nil || tx.Dialector == nil || tx.Dialector.Name() != "postgres" {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	caller, e := types.CareerScopeFromContext(tx.Statement.Context)
	if e != nil || caller != s {
		return nil, types.ErrCareerForbidden
	}
	if !structureID(datasetID) || revision < 1 || revision > types.CareerEvaluationMaxRevisions || !projectionPurpose(purpose) || k < 1 || k > 5 {
		return nil, types.ErrCareerEvaluationInvalid
	}
	bounded, cancel := context.WithTimeout(tx.Statement.Context, 25*time.Second)
	defer cancel()
	defer func() {
		if err != nil {
			out = nil
			err = evaluationNativeError(bounded, err)
		}
	}()
	db := tx.Session(&gorm.Session{Logger: logger.Discard}).WithContext(bounded)
	if err = db.Exec("SET LOCAL statement_timeout='20s'; SET LOCAL lock_timeout='2s'; SET LOCAL max_parallel_workers_per_gather=0; SET LOCAL max_parallel_maintenance_workers=0").Error; err != nil {
		return nil, err
	}
	if err = structureLock(db, s); err != nil {
		return nil, err
	}
	member, err := careerActiveMembership(db, s, true)
	if err != nil {
		return nil, err
	}
	row, err := evaluationFind(db, s, datasetID)
	if err != nil {
		return nil, err
	}
	// Historical dataset revisions are explicit frozen inputs. The complete
	// registry still reauthorizes history, while live eligibility applies to
	// every unit of this selected snapshot, not retired unrelated catalog items.
	view, err := evaluationRead(db, s, row, revision)
	if err != nil {
		return nil, err
	}
	units, queries, until, err := evaluationNativeManifest(db, s, view, purpose, k)
	if err != nil {
		return nil, err
	}
	deadline, stop := context.WithDeadline(bounded, until)
	defer stop()
	db = db.WithContext(deadline)
	check := func() error {
		if e := deadline.Err(); e != nil {
			return e
		}
		current, e := careerActiveMembership(db, s, true)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(member, current) {
			return types.ErrCareerConflict
		}
		actual, _, _, e := evaluationNativeManifest(db, s, view, purpose, k)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(units, actual) {
			return types.ErrCareerConflict
		}
		return nil
	}
	out, err = postgres.SearchCareerEvaluationMemoryBatch(db, units, queries, k, check)
	if err != nil {
		return nil, err
	}
	if err = check(); err != nil {
		return nil, err
	}
	return out, nil
}

func evaluationNativeManifest(tx *gorm.DB, s types.CareerScope, view *types.CareerEvaluationDatasetView, purpose string, k int) ([]postgres.CareerEvaluationMemoryUnit, []postgres.CareerEvaluationMemoryQuery, time.Time, error) {
	if view == nil || len(view.Evidence) < 1 || len(view.Evidence) > 5 || len(view.Cases) < 1 || len(view.Cases) > 50 || k > len(view.Evidence) {
		return nil, nil, time.Time{}, types.ErrCareerEvaluationInvalid
	}
	units := []postgres.CareerEvaluationMemoryUnit{}
	seen := map[string]bool{}
	var until time.Time
	for _, evidence := range view.Evidence {
		if evidence.SourceKind != "memory" || evidence.MemoryRef == nil || evidence.MemoryBasis == nil || seen[evidence.MemoryRef.MemoryID] {
			return nil, nil, time.Time{}, types.ErrCareerEvaluationInvalid
		}
		seen[evidence.MemoryRef.MemoryID] = true
		root, e := memoryFind(tx, s, evidence.MemoryRef.MemoryID)
		if e != nil {
			return nil, nil, time.Time{}, e
		}
		if root.CurrentRevision != evidence.MemoryRef.Revision {
			return nil, nil, time.Time{}, types.ErrCareerConflict
		}
		memory, e := memoryRead(tx, s, root, evidence.MemoryRef.Revision)
		if e != nil {
			return nil, nil, time.Time{}, e
		}
		now, e := projectionNow(tx)
		if e != nil {
			return nil, nil, time.Time{}, e
		}
		if memory.SourceState.Changed || memory.ConfirmedRevision == nil || *memory.ConfirmedRevision != memory.Revision || careermemory.CanUse(&memory.CareerMemorySnapshot, purpose, now) != nil || memory.Content != evidence.Quote || structureDigest(memory.Content) != evidence.MemoryBasis.ContentSHA256 {
			return nil, nil, time.Time{}, types.ErrCareerConflict
		}
		if until.IsZero() || memory.UsagePolicy.UseUntil.Before(until) {
			until = memory.UsagePolicy.UseUntil
		}
		units = append(units, postgres.CareerEvaluationMemoryUnit{EvidenceID: evidence.ID, MemoryID: memory.ID, Revision: memory.Revision, Content: memory.Content, ContentSHA256: evidence.MemoryBasis.ContentSHA256})
	}
	queries := []postgres.CareerEvaluationMemoryQuery{}
	for _, c := range view.Cases {
		if len(c.Question) > 4096 || !types.InterviewTextValid(c.Question, 1000, false) {
			return nil, nil, time.Time{}, types.ErrCareerEvaluationInvalid
		}
		queries = append(queries, postgres.CareerEvaluationMemoryQuery{CaseID: c.ID, Text: c.Question})
	}
	return units, queries, until, nil
}

func evaluationNativeError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, safe := range []error{context.Canceled, context.DeadlineExceeded, types.ErrCareerEvaluationInvalid, types.ErrCareerEvaluationLimit, types.ErrCareerConflict, types.ErrCareerNotFound, types.ErrCareerForbidden, types.ErrCareerUnauthorized} {
		if errors.Is(err, safe) {
			return safe
		}
	}
	return types.ErrCareerNativeIndexUnavailable
}
