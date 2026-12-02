package service

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careeropenviking"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type recallServiceRepo struct {
	interfaces.CareerMemoryRecallRepository
	mu                                      sync.Mutex
	view                                    types.CareerRecallView
	dispatch                                types.CareerRecallDispatch
	prepared                                types.CareerRecallPrepare
	consumedKey, consumedRecipient, failure string
	consumes, completes, failures, checks   int
	candidates                              []types.CareerRecallCandidate
	checkError, completeError, failError    error
	failContextError                        error
	replay                                  bool
}

func (r *recallServiceRepo) Issue(_ context.Context, in types.CareerRecallPrepare) (*types.CareerRecallView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.prepared = in
	v := r.view
	return &v, nil
}
func (r *recallServiceRepo) View(context.Context, string) (*types.CareerRecallView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.view
	return &v, nil
}
func (r *recallServiceRepo) Consume(_ context.Context, _ string, recipient, key string) (*types.CareerRecallDispatch, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.consumes++
	r.consumedKey, r.consumedRecipient = key, recipient
	d := r.dispatch
	d.Replayed = r.replay
	if !d.Replayed {
		r.view.Status = "sending"
		r.view.DeliveryMayHaveOccurred = true
	}
	return &d, nil
}
func (r *recallServiceRepo) Check(context.Context, string, string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checks++
	return r.checkError
}
func (r *recallServiceRepo) Complete(_ context.Context, _ string, _ string, hits []types.CareerRecallCandidate) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.completes++
	r.candidates = append([]types.CareerRecallCandidate(nil), hits...)
	if r.completeError == nil {
		r.view.Status = "succeeded"
	}
	return r.completeError
}
func (r *recallServiceRepo) Fail(ctx context.Context, _ string, code string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failures++
	r.failure = code
	r.failContextError = ctx.Err()
	r.view.Status = "unknown"
	r.view.ErrorCode = code
	return r.failError
}
func (r *recallServiceRepo) Result(context.Context, string, string) (*types.CareerRecallResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	hits := []types.CareerRecallHit{}
	if r.view.Status == "succeeded" {
		for _, candidate := range r.candidates {
			m := r.view.Selected[0]
			hits = append(hits, types.CareerRecallHit{CareerRecallMemory: m, Score: candidate.Score})
		}
	}
	return &types.CareerRecallResult{Query: r.view, Available: r.view.Status == "succeeded", Hits: hits}, nil
}

type recallServiceRemote struct {
	calls int
	find  func(context.Context, types.CareerScope, []careeropenviking.Ref, string, int) ([]careeropenviking.Candidate, error)
}

func (r *recallServiceRemote) FindSelected(ctx context.Context, s types.CareerScope, refs []careeropenviking.Ref, q string, k int) ([]careeropenviking.Candidate, error) {
	r.calls++
	return r.find(ctx, s, refs, q, k)
}
func recallServiceFixture() (*CareerMemoryRecallService, *recallServiceRepo, *recallServiceRemote, context.Context, careeropenviking.Ref) {
	_, ctx, _ := compositionFixture()
	now := time.Now().UTC()
	ref := careeropenviking.Ref{MemoryID: uuid.NewString(), Revision: 2, Generation: uuid.NewString()}
	selected := types.CareerRecallMemory{ProjectionID: ref.Generation, MemoryID: ref.MemoryID, MemoryRevision: 2, Kind: "preference", Content: "SYNTHETIC_PRIVATE canonical confirmed memory", UseUntil: now.Add(time.Hour)}
	view := types.CareerRecallView{ID: uuid.NewString(), Query: "preview query", Purpose: "interview_practice", Destination: "http://127.0.0.1:18105", TopK: 2, Status: "awaiting_consent", CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute), Selected: []types.CareerRecallMemory{selected}}
	repo := &recallServiceRepo{view: view, dispatch: types.CareerRecallDispatch{View: view, Text: "frozen separately confirmed query", Refs: []types.CareerRecallRef{{ProjectionID: ref.Generation, MemoryID: ref.MemoryID, MemoryRevision: ref.Revision}}, DeadlineAt: now.Add(20 * time.Second)}}
	remote := &recallServiceRemote{find: func(context.Context, types.CareerScope, []careeropenviking.Ref, string, int) ([]careeropenviking.Candidate, error) {
		return []careeropenviking.Candidate{{Ref: ref, Score: 2.4}}, nil
	}}
	worker := NewCareerProjectionWorker(newProjectionWorkerRepo(), &projectionWorkerRemote{}, projectionWorkerRecipient, true)
	worker.running.Store(true)
	config := CareerProjectionConfig{Enabled: true, Destination: view.Destination, RecipientDigest: projectionWorkerRecipient}
	return NewCareerMemoryRecallService(repo, remote, config, worker), repo, remote, ctx, ref
}

func TestCareerMemoryRecallServiceUsesFrozenQueryAndExactDispatchRefs(t *testing.T) {
	s, r, remote, ctx, ref := recallServiceFixture()
	remote.find = func(call context.Context, scope types.CareerScope, refs []careeropenviking.Ref, query string, k int) ([]careeropenviking.Candidate, error) {
		require.Equal(t, types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}, scope)
		require.Equal(t, []careeropenviking.Ref{ref}, refs)
		require.Equal(t, r.dispatch.Text, query)
		require.Equal(t, 2, k)
		deadline, ok := call.Deadline()
		require.True(t, ok)
		require.Equal(t, r.dispatch.DeadlineAt, deadline)
		return []careeropenviking.Candidate{{Ref: ref, Score: 2.4}}, nil
	}
	in := types.CareerRecallIssue{ProjectionIDs: []string{ref.Generation}, Purpose: "interview_practice", Query: "user input unchanged", TopK: 2}
	_, e := s.Issue(ctx, in)
	require.NoError(t, e)
	require.Equal(t, in, r.prepared.CareerRecallIssue)
	require.Equal(t, s.config.Destination, r.prepared.Destination)
	require.Equal(t, s.config.RecipientDigest, r.prepared.RecipientDigest)
	require.Zero(t, remote.calls)
	key := uuid.NewString()
	out, e := s.Send(ctx, r.view.ID, true, key)
	require.NoError(t, e)
	require.Equal(t, "succeeded", out.Query.Status)
	require.True(t, out.Available)
	require.Equal(t, r.view.Selected[0].Content, out.Hits[0].Content)
	require.Equal(t, 1, remote.calls)
	require.Equal(t, 1, r.consumes)
	require.Equal(t, 1, r.completes)
	require.Len(t, r.consumedKey, 64)
	require.NotEqual(t, key, r.consumedKey)
	require.Equal(t, s.config.RecipientDigest, r.consumedRecipient)
	// Already possible sends are read-only receipts even if a fresh key is supplied.
	_, e = s.Send(ctx, r.view.ID, true, uuid.NewString())
	require.NoError(t, e)
	require.Equal(t, 1, remote.calls)
	require.Equal(t, 1, r.consumes)
}
func TestCareerMemoryRecallServiceApprovalAndAvailabilityGate(t *testing.T) {
	s, r, remote, ctx, _ := recallServiceFixture()
	_, e := s.Send(ctx, r.view.ID, false, uuid.NewString())
	require.ErrorIs(t, e, types.ErrCareerRecallInvalid)
	_, e = s.Send(ctx, r.view.ID, true, "not-a-valid-public-key")
	require.ErrorIs(t, e, types.ErrCareerRecallInvalid)
	_, e = s.Send(context.Background(), r.view.ID, true, uuid.NewString())
	require.Error(t, e)
	s.config.Enabled = false
	caps, e := s.Capabilities(ctx)
	require.NoError(t, e)
	require.False(t, caps.Available)
	require.False(t, caps.RecallAvailable)
	_, e = s.Send(ctx, r.view.ID, true, uuid.NewString())
	require.ErrorIs(t, e, types.ErrCareerNativeIndexUnavailable)
	require.Zero(t, r.consumes)
	require.Zero(t, remote.calls)
}
func TestCareerMemoryRecallServiceConsumedReplayNeverCallsRemote(t *testing.T) {
	s, r, remote, ctx, _ := recallServiceFixture()
	r.replay = true
	_, e := s.Send(ctx, r.view.ID, true, uuid.NewString())
	require.NoError(t, e)
	require.Equal(t, 1, r.consumes)
	require.Zero(t, remote.calls)
	require.Zero(t, r.completes)
}
func TestCareerMemoryRecallServiceUnknownIsFixedAndNeverResent(t *testing.T) {
	s, r, remote, ctx, _ := recallServiceFixture()
	remote.find = func(context.Context, types.CareerScope, []careeropenviking.Ref, string, int) ([]careeropenviking.Candidate, error) {
		return nil, errors.New("SYNTHETIC_PRIVATE upstream key and body")
	}
	out, e := s.Send(ctx, r.view.ID, true, uuid.NewString())
	require.NoError(t, e)
	require.Equal(t, "unknown", out.Query.Status)
	require.Equal(t, "provider_failed", out.Query.ErrorCode)
	require.NotContains(t, out.Query.ErrorCode, "SYNTHETIC_PRIVATE")
	require.Equal(t, 1, r.failures)
	require.Equal(t, 1, remote.calls)
	require.Nil(t, r.failContextError)
	_, e = s.Send(ctx, r.view.ID, true, uuid.NewString())
	require.NoError(t, e)
	require.Equal(t, 1, remote.calls)
	require.Equal(t, 1, r.consumes)
}
func TestCareerMemoryRecallServiceRejectsInvalidCandidateSet(t *testing.T) {
	for _, scenario := range []string{"unselected", "duplicate", "too_many", "nan", "infinite"} {
		t.Run(scenario, func(t *testing.T) {
			s, r, remote, ctx, ref := recallServiceFixture()
			hits := []careeropenviking.Candidate{{Ref: ref, Score: 2.4}}
			switch scenario {
			case "unselected":
				hits[0].Ref.Generation = uuid.NewString()
			case "duplicate":
				hits = append(hits, hits[0])
			case "too_many":
				hits = append(hits, hits[0], hits[0])
			case "nan":
				hits[0].Score = math.NaN()
			case "infinite":
				hits[0].Score = math.Inf(1)
			}
			remote.find = func(context.Context, types.CareerScope, []careeropenviking.Ref, string, int) ([]careeropenviking.Candidate, error) {
				return hits, nil
			}
			out, e := s.Send(ctx, r.view.ID, true, uuid.NewString())
			require.NoError(t, e)
			require.Equal(t, "unknown", out.Query.Status)
			require.Equal(t, "invalid_output", r.failure)
			require.Zero(t, r.completes)
			require.Empty(t, out.Hits)
			require.Equal(t, 1, remote.calls)
		})
	}
}
func TestCareerMemoryRecallServiceWatchCancelsInvalidatedQuery(t *testing.T) {
	s, r, remote, ctx, _ := recallServiceFixture()
	r.checkError = types.ErrCareerConflict
	remote.find = func(call context.Context, _ types.CareerScope, _ []careeropenviking.Ref, _ string, _ int) ([]careeropenviking.Candidate, error) {
		select {
		case <-call.Done():
			return nil, call.Err()
		case <-time.After(2 * time.Second):
			return nil, errors.New("test did not observe cancellation")
		}
	}
	start := time.Now()
	out, e := s.Send(ctx, r.view.ID, true, uuid.NewString())
	require.NoError(t, e)
	require.Less(t, time.Since(start), time.Second)
	require.Equal(t, "cancelled", out.Query.ErrorCode)
	require.Greater(t, r.checks, 0)
	require.Zero(t, r.completes)
}
func TestCareerMemoryRecallServiceDisconnectedCallerGetsFreshFailureTransaction(t *testing.T) {
	s, r, remote, ctx, _ := recallServiceFixture()
	call, cancel := context.WithCancel(ctx)
	remote.find = func(c context.Context, _ types.CareerScope, _ []careeropenviking.Ref, _ string, _ int) ([]careeropenviking.Candidate, error) {
		cancel()
		<-c.Done()
		return nil, c.Err()
	}
	out, e := s.Send(call, r.view.ID, true, uuid.NewString())
	require.NoError(t, e)
	require.Equal(t, "cancelled", out.Query.ErrorCode)
	require.Equal(t, 1, r.failures)
	require.Nil(t, r.failContextError)
	require.Zero(t, r.completes)
}
func TestCareerMemoryRecallServiceCompletionFailureDoesNotPublish(t *testing.T) {
	s, r, _, ctx, _ := recallServiceFixture()
	r.completeError = errors.New("SYNTHETIC_PRIVATE driver detail")
	out, e := s.Send(ctx, r.view.ID, true, uuid.NewString())
	require.NoError(t, e)
	require.Equal(t, "unknown", out.Query.Status)
	require.Equal(t, "configuration_changed", out.Query.ErrorCode)
	require.Empty(t, out.Hits)
	require.Equal(t, 1, r.failures)
	require.False(t, strings.Contains(out.Query.ErrorCode, "driver"))
}

type recallMaintenanceRepo struct {
	interfaces.CareerMemoryRecallRepository
	called chan struct{}
}

func (r *recallMaintenanceRepo) PurgeExpired(ctx context.Context) error {
	select {
	case r.called <- struct{}{}:
	default:
	}
	return errors.New("SYNTHETIC_PRIVATE driver error must remain internal")
}
func TestCareerMemoryRecallLocalMaintenanceRunsWithoutRemote(t *testing.T) {
	r := &recallMaintenanceRepo{called: make(chan struct{}, 1)}
	w := NewCareerRecallMaintenance(r)
	_, owner, _ := compositionFixture()
	require.ErrorIs(t, w.Run(owner), types.ErrCareerForbidden)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case <-r.called:
	case <-time.After(time.Second):
		t.Fatal("local cleanup did not run")
	}
	require.ErrorIs(t, w.Run(context.Background()), types.ErrCareerConflict)
	cancel()
	select {
	case e := <-done:
		require.ErrorIs(t, e, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("local cleanup did not stop")
	}
	require.ErrorIs(t, NewCareerRecallMaintenance(nil).Run(context.Background()), types.ErrCareerNativeIndexUnavailable)
}
