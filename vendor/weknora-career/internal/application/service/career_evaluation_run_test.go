package service

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careeropenviking"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type evaluationRunRepoDouble struct {
	interfaces.CareerEvaluationRunRepository
	mu                                                     sync.Mutex
	row                                                    types.CareerEvaluationRun
	dispatch                                               types.CareerEvaluationRunDispatch
	issued                                                 types.CareerEvaluationRunIssue
	nativeErr, checkErr                                    error
	nativeDone, consumed                                   bool
	confirms, claims, consumes, completes, fails, releases int
	checkCalls                                             atomic.Int32
	checkAfter                                             int32
	code                                                   string
	hits                                                   []types.CareerEvaluationRankedHit
	completedContextError                                  error
	key                                                    string
}

func (r *evaluationRunRepoDouble) Authorize(context.Context) error         { return nil }
func (r *evaluationRunRepoDouble) Available(context.Context) (bool, error) { return true, nil }
func (r *evaluationRunRepoDouble) Issue(_ context.Context, in types.CareerEvaluationRunIssue) (*types.CareerEvaluationRun, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.issued = in
	v := r.row
	return &v, nil
}
func (r *evaluationRunRepoDouble) Get(context.Context, string) (*types.CareerEvaluationRun, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.row
	return &v, nil
}
func (r *evaluationRunRepoDouble) Confirm(_ context.Context, in types.CareerEvaluationRunConfirm) (*types.CareerEvaluationRun, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.confirms++
	if r.key != "" && r.key != in.RequestKey {
		return nil, false, types.ErrCareerConflict
	}
	fresh := r.key == ""
	r.key = in.RequestKey
	now := time.Now()
	r.row.ConfirmedAt = &now
	r.row.Status = "queued"
	v := r.row
	return &v, fresh, nil
}
func (r *evaluationRunRepoDouble) Claim(context.Context, string, string) (*types.CareerEvaluationRunLease, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.claims++
	return &types.CareerEvaluationRunLease{ID: r.row.ID, Token: uuid.NewString()}, nil
}
func (r *evaluationRunRepoDouble) Native(context.Context, types.CareerEvaluationRunLease, string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nativeDone = r.nativeErr == nil
	return r.nativeErr
}
func (r *evaluationRunRepoDouble) Consume(context.Context, types.CareerEvaluationRunLease, string) (*types.CareerEvaluationRunDispatch, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.consumes++
	if r.consumed {
		return nil, nil
	}
	r.consumed = true
	d := r.dispatch
	return &d, nil
}
func (r *evaluationRunRepoDouble) Check(context.Context, types.CareerEvaluationRunLease, string, string) error {
	n := r.checkCalls.Add(1)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.checkAfter == 0 || n >= r.checkAfter {
		return r.checkErr
	}
	return nil
}
func (r *evaluationRunRepoDouble) Complete(ctx context.Context, _ types.CareerEvaluationRunLease, _ string, _ string, hits []types.CareerEvaluationRankedHit, _ float64, code string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.completes++
	r.code = code
	r.hits = hits
	r.completedContextError = ctx.Err()
	return nil
}
func (r *evaluationRunRepoDouble) Fail(_ context.Context, _ types.CareerEvaluationRunLease, code string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fails++
	r.code = code
	return nil
}
func (r *evaluationRunRepoDouble) Release(context.Context, types.CareerEvaluationRunLease) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.releases++
	return nil
}
func (r *evaluationRunRepoDouble) Pending(context.Context) ([]string, error) { return nil, nil }

func evaluationRunServiceFixture(t *testing.T) (*CareerEvaluationRunService, *evaluationRunRepoDouble, *recallServiceRemote, context.Context, careeropenviking.Ref) {
	t.Helper()
	_, owner, _ := compositionFixture()
	scope, e := types.CareerScopeFromContext(owner)
	require.NoError(t, e)
	ref := careeropenviking.Ref{MemoryID: uuid.NewString(), Revision: 2, Generation: uuid.NewString()}
	request, e := careeropenviking.DescribeSelected(scope, []careeropenviking.Ref{ref}, "SYNTHETIC exact query 😀", 1)
	require.NoError(t, e)
	caseID := uuid.NewString()
	id := uuid.NewString()
	now := time.Now().UTC()
	d := types.CareerEvaluationRunDisclosure{ProtocolVersion: types.CareerEvaluationRunProtocol, DatasetID: uuid.NewString(), DatasetRevision: 1, Purpose: "interview_practice", K: 1, NativeAlgorithm: types.CareerEvaluationNativeAlgorithm, NativeEngineVersion: types.CareerEvaluationNativeEngine, Destination: "http://127.0.0.1:18105", RecipientDigest: projectionWorkerRecipient, Manifest: []types.CareerEvaluationRunManifest{{EvidenceID: uuid.NewString(), MemoryID: ref.MemoryID, Revision: ref.Revision, ContentSHA256: strings.Repeat("b", 64), ProjectionID: ref.Generation, UseUntil: now.Add(time.Hour), NativeUseUntil: now.Add(time.Hour)}}, Cases: []types.CareerEvaluationRunQuery{{CaseID: caseID, Query: request.Body.Query, Request: *request}}}
	row := types.CareerEvaluationRun{ID: id, DatasetID: d.DatasetID, DatasetRevision: 1, Status: "awaiting_consent", Disclosure: d, PayloadDigest: evaluationDisclosureDigest(d), NativeStatus: "pending"}
	repo := &evaluationRunRepoDouble{row: row, dispatch: types.CareerEvaluationRunDispatch{RunID: id, CaseID: caseID, SendID: uuid.NewString(), Scope: scope, Disclosure: d, RequestDigest: careeropenviking.SelectedRequestDigest(*request), DeadlineAt: now.Add(5 * time.Second)}}
	remote := &recallServiceRemote{find: func(context.Context, types.CareerScope, []careeropenviking.Ref, string, int) ([]careeropenviking.Candidate, error) {
		return []careeropenviking.Candidate{{Ref: ref, Score: 1.5}}, nil
	}}
	worker := NewCareerProjectionWorker(newProjectionWorkerRepo(), &projectionWorkerRemote{}, projectionWorkerRecipient, true)
	worker.running.Store(true)
	s := NewCareerEvaluationRunService(repo, remote, CareerEvaluationRunConfig{Enabled: true}, CareerProjectionConfig{Enabled: true, Destination: d.Destination, RecipientDigest: d.RecipientDigest}, worker, func(context.Context, string) error { return nil })
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		require.NoError(t, s.Shutdown(ctx))
	})
	return s, repo, remote, owner, ref
}
func TestCareerEvaluationRunServiceExplicitWholeBatchConfirmAndRecovery(t *testing.T) {
	s, r, remote, ctx, _ := evaluationRunServiceFixture(t)
	in := types.CareerEvaluationRunIssueWrite{DatasetRevision: 1, Purpose: "interview_practice", K: 1, ProjectionIDs: []string{r.row.Disclosure.Manifest[0].ProjectionID}}
	_, e := s.Issue(ctx, r.row.DatasetID, in)
	require.NoError(t, e)
	require.Equal(t, in, r.issued.CareerEvaluationRunIssueWrite)
	require.Equal(t, s.projection.RecipientDigest, r.issued.RecipientDigest)
	require.Zero(t, remote.calls)
	_, e = s.Confirm(ctx, r.row.ID, types.CareerEvaluationRunConfirmWrite{IdempotencyKey: uuid.NewString()})
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
	require.Zero(t, r.confirms)
	enqueued := 0
	s.enqueue = func(context.Context, string) error { enqueued++; return nil }
	confirm := types.CareerEvaluationRunConfirmWrite{ApproveConfirmed: true, IdempotencyKey: uuid.NewString()}
	_, e = s.Confirm(ctx, r.row.ID, confirm)
	require.NoError(t, e)
	require.Equal(t, 1, enqueued)
	s.config.Enabled = false
	_, e = s.Confirm(ctx, r.row.ID, confirm)
	require.NoError(t, e)
	require.Equal(t, 1, enqueued)
	require.Zero(t, remote.calls)
}
func TestCareerEvaluationRunWorkerUsesPersistedExactManifestAndNeverResendsUnknown(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "unknown"}[unknown], func(t *testing.T) {
			s, r, remote, _, ref := evaluationRunServiceFixture(t)
			remote.find = func(call context.Context, scope types.CareerScope, refs []careeropenviking.Ref, q string, k int) ([]careeropenviking.Candidate, error) {
				require.True(t, r.nativeDone)
				require.GreaterOrEqual(t, r.checkCalls.Load(), int32(1))
				require.Equal(t, r.dispatch.Scope, scope)
				require.Equal(t, []careeropenviking.Ref{ref}, refs)
				require.Equal(t, r.dispatch.Disclosure.Cases[0].Query, q)
				require.Equal(t, 1, k)
				if unknown {
					return nil, errors.New("SYNTHETIC_PRIVATE provider URL/key/body")
				}
				return []careeropenviking.Candidate{{Ref: ref, Score: 1.5}}, nil
			}
			require.NoError(t, s.Handle(context.Background(), r.row.ID))
			require.NoError(t, s.Handle(context.Background(), r.row.ID))
			require.Equal(t, 1, remote.calls)
			require.Equal(t, 1, r.completes)
			require.Nil(t, r.completedContextError)
			if unknown {
				require.Equal(t, "provider_failed", r.code)
				require.Empty(t, r.hits)
			} else {
				require.Empty(t, r.code)
				require.Equal(t, r.row.Disclosure.Manifest[0].EvidenceID, r.hits[0].EvidenceID)
			}
		})
	}
}
func TestCareerEvaluationRunWorkerDenyNativePrecheckAndPrivateQueueContext(t *testing.T) {
	for _, kind := range []string{"disabled", "owner_context", "invalid_id", "native_failed", "sync_check"} {
		t.Run(kind, func(t *testing.T) {
			s, r, remote, owner, _ := evaluationRunServiceFixture(t)
			ctx := context.Background()
			id := r.row.ID
			switch kind {
			case "disabled":
				s.config.Enabled = false
			case "owner_context":
				ctx = owner
			case "invalid_id":
				id = "not-uuid"
			case "native_failed":
				r.nativeErr = errors.New("SYNTHETIC_PRIVATE SQL")
			case "sync_check":
				r.checkErr = types.ErrCareerConflict
			}
			e := s.Handle(ctx, id)
			if kind != "sync_check" {
				require.Error(t, e)
			} else {
				require.NoError(t, e)
				require.Equal(t, "context_changed", r.code)
			}
			require.Zero(t, remote.calls)
			if kind == "native_failed" {
				require.Equal(t, 1, r.fails)
				require.Equal(t, "native_failed", r.code)
				require.Zero(t, r.consumes)
			}
		})
	}
}
func TestCareerEvaluationRunWorkerRejectsForeignDuplicateNonfiniteOutput(t *testing.T) {
	for _, kind := range []string{"foreign", "duplicate", "nan", "inf"} {
		t.Run(kind, func(t *testing.T) {
			s, r, remote, _, ref := evaluationRunServiceFixture(t)
			remote.find = func(context.Context, types.CareerScope, []careeropenviking.Ref, string, int) ([]careeropenviking.Candidate, error) {
				hits := []careeropenviking.Candidate{{Ref: ref, Score: 1}}
				switch kind {
				case "foreign":
					hits[0].Ref.Generation = uuid.NewString()
				case "duplicate":
					hits = append(hits, hits[0])
				case "nan":
					hits[0].Score = math.NaN()
				case "inf":
					hits[0].Score = math.Inf(1)
				}
				return hits, nil
			}
			require.NoError(t, s.Handle(context.Background(), r.row.ID))
			require.Equal(t, "invalid_output", r.code)
			require.Empty(t, r.hits)
			require.Equal(t, 1, remote.calls)
		})
	}
}
func TestCareerEvaluationRunWorkerWatchCancelsAndCompletesAfterDisconnect(t *testing.T) {
	s, r, remote, _, _ := evaluationRunServiceFixture(t)
	r.checkErr = types.ErrCareerConflict
	r.checkAfter = 2
	remote.find = func(ctx context.Context, _ types.CareerScope, _ []careeropenviking.Ref, _ string, _ int) ([]careeropenviking.Candidate, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	require.NoError(t, s.Handle(context.Background(), r.row.ID))
	require.Equal(t, "cancelled", r.code)
	require.Nil(t, r.completedContextError)
	require.Equal(t, 1, remote.calls)
	s, r, remote, _, _ = evaluationRunServiceFixture(t)
	call, cancel := context.WithCancel(context.Background())
	remote.find = func(context.Context, types.CareerScope, []careeropenviking.Ref, string, int) ([]careeropenviking.Candidate, error) {
		cancel()
		return nil, context.Canceled
	}
	require.ErrorIs(t, s.Handle(call, r.row.ID), context.Canceled)
	require.Equal(t, 1, r.completes)
	require.Nil(t, r.completedContextError)
}

func TestCareerEvaluationRunShutdownCancelsSendAndWaitsForDurableUnknown(t *testing.T) {
	s, r, remote, _, _ := evaluationRunServiceFixture(t)
	entered := make(chan struct{})
	remote.find = func(ctx context.Context, _ types.CareerScope, _ []careeropenviking.Ref, _ string, _ int) ([]careeropenviking.Candidate, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	finished := make(chan error, 1)
	go func() { finished <- s.Handle(context.Background(), r.row.ID) }()
	<-entered
	stop, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, s.Shutdown(stop))
	require.ErrorIs(t, <-finished, context.Canceled)
	require.Equal(t, 1, remote.calls)
	require.Equal(t, 1, r.completes)
	require.Equal(t, "cancelled", r.code)
	require.Nil(t, r.completedContextError)
	require.ErrorIs(t, s.Handle(context.Background(), r.row.ID), types.ErrCareerEvaluationRunUnavailable)
}
