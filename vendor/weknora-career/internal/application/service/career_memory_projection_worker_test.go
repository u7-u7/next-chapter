package service

import (
	"context"
	"errors"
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

const projectionWorkerRecipient = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type projectionWorkerRepo struct {
	interfaces.CareerMemoryProjectionRepository
	mu                         sync.Mutex
	row                        types.CareerMemoryProjection
	memory                     types.CareerMemorySnapshot
	consumes, claims, finishes int
	observation                types.CareerProjectionObservation
	acknowledged               bool
	denyBody                   bool
	workError                  error
	finishError                error
	finishContextError         error
	leaseDuration              time.Duration
}

func newProjectionWorkerRepo() *projectionWorkerRepo {
	now := time.Now().UTC()
	memoryID, projectionID := uuid.NewString(), uuid.NewString()
	return &projectionWorkerRepo{
		row: types.CareerMemoryProjection{ID: projectionID, MemoryID: memoryID, MemoryRevision: 2, TenantID: 17, SubjectID: "web_user:synthetic-owner", RecipientDigest: projectionWorkerRecipient, BodySHA256: strings.Repeat("b", 64), UseUntil: now.Add(time.Hour)},
		memory: types.CareerMemorySnapshot{ID: memoryID, Revision: 2, Status: types.CareerMemoryConfirmed,
			CareerMemoryContent: types.CareerMemoryContent{Kind: "preference", Content: "SYNTHETIC_PRIVATE 请先问我一个练习问题。"}},
	}
}
func (r *projectionWorkerRepo) Claim(context.Context) (*types.CareerProjectionLease, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.claims++
	duration := r.leaseDuration
	if duration == 0 {
		duration = 30 * time.Second
	}
	token, until := uuid.NewString(), time.Now().Add(duration)
	r.row.LeaseToken, r.row.LeaseUntil = &token, &until
	return &types.CareerProjectionLease{ID: r.row.ID, Token: token}, nil
}
func (r *projectionWorkerRepo) Work(ctx context.Context, lease types.CareerProjectionLease, recipient string) (*types.CareerMemoryProjection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if r.workError != nil {
		return nil, r.workError
	}
	if r.row.LeaseToken == nil || lease.ID != r.row.ID || lease.Token != *r.row.LeaseToken || recipient != r.row.RecipientDigest {
		return nil, nil
	}
	row := r.row
	return &row, nil
}
func (r *projectionWorkerRepo) ConsumeWrite(_ context.Context, _ types.CareerProjectionLease, _ string) (*types.CareerMemorySnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.consumes++
	if r.denyBody || r.row.SendStartedAt != nil {
		return nil, nil
	}
	now := time.Now()
	r.row.SendStartedAt = &now
	memory := r.memory
	return &memory, nil
}
func (r *projectionWorkerRepo) Complete(ctx context.Context, _ types.CareerProjectionLease, observation types.CareerProjectionObservation, acknowledged bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.finishes++
	r.observation, r.acknowledged, r.finishContextError = observation, acknowledged, ctx.Err()
	if acknowledged {
		now := time.Now()
		r.row.AcknowledgedAt = &now
	}
	return r.finishError
}
func (r *projectionWorkerRepo) retire() {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	r.row.RetiredAt = &now
}

type projectionWorkerRemote struct {
	writes, deletes, observes int
	write                     func(context.Context, types.CareerScope, careeropenviking.Ref, *types.CareerMemorySnapshot) error
	deleteError, observeError error
	observation               *careeropenviking.Observation
}

func (r *projectionWorkerRemote) Write(ctx context.Context, scope types.CareerScope, ref careeropenviking.Ref, memory *types.CareerMemorySnapshot) error {
	r.writes++
	if r.write != nil {
		return r.write(ctx, scope, ref, memory)
	}
	return nil
}
func (r *projectionWorkerRemote) Delete(context.Context, types.CareerScope, careeropenviking.Ref) error {
	r.deletes++
	return r.deleteError
}
func (r *projectionWorkerRemote) Observe(context.Context, types.CareerScope, careeropenviking.Ref, string) (*careeropenviking.Observation, error) {
	r.observes++
	if r.observation == nil {
		return &careeropenviking.Observation{ContentState: "matching", MetadataState: "present", RetrievalState: "visible"}, r.observeError
	}
	return r.observation, r.observeError
}

func TestCareerProjectionWorkerOneSendAndUnknownReconcile(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(map[bool]string{false: "acknowledged", true: "lost acknowledgement"}[lost], func(t *testing.T) {
			r := newProjectionWorkerRepo()
			remote := &projectionWorkerRemote{write: func(ctx context.Context, scope types.CareerScope, ref careeropenviking.Ref, memory *types.CareerMemorySnapshot) error {
				require.Equal(t, types.CareerScope{TenantID: 17, SubjectID: "web_user:synthetic-owner"}, scope)
				require.Equal(t, r.row.ID, ref.Generation)
				require.Equal(t, memory.ID, ref.MemoryID)
				require.Equal(t, memory.Revision, ref.Revision)
				deadline, ok := ctx.Deadline()
				require.True(t, ok)
				require.LessOrEqual(t, time.Until(deadline), 20*time.Second)
				if lost {
					return errors.New("SYNTHETIC_PRIVATE provider diagnostics and secret")
				}
				return nil
			}}
			w := NewCareerProjectionWorker(r, remote, projectionWorkerRecipient, true)
			e := w.RunOnce(context.Background())
			if lost {
				require.ErrorIs(t, e, careeropenviking.ErrUnavailable)
				require.NotContains(t, e.Error(), "SYNTHETIC_PRIVATE")
			} else {
				require.NoError(t, e)
			}
			require.Equal(t, !lost, r.acknowledged)
			require.NoError(t, w.RunOnce(context.Background()))
			require.Equal(t, 1, remote.writes)
			require.Equal(t, 1, r.consumes)
			require.True(t, r.observation.Matching)
			require.False(t, r.acknowledged, "read-back never settles the original sender")
			require.Equal(t, 2, r.finishes)
		})
	}
}

func TestCareerProjectionWorkerRetiredCleanupAndUnknownErrors(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		deleteError, observeError error
		wantAbsent                bool
		wantObserves              int
	}{
		{name: "exact absence", wantAbsent: true, wantObserves: 1},
		{name: "explicit delete not found", deleteError: careeropenviking.ErrNotFound, wantAbsent: true, wantObserves: 1},
		{name: "authorization denied", deleteError: careeropenviking.ErrUnauthorized},
		{name: "partial observation error", observeError: careeropenviking.ErrUnavailable, wantObserves: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newProjectionWorkerRepo()
			r.retire()
			remote := &projectionWorkerRemote{deleteError: tc.deleteError, observeError: tc.observeError,
				observation: &careeropenviking.Observation{ContentState: "absent", MetadataState: "absent", RetrievalState: "absent"}}
			w := NewCareerProjectionWorker(r, remote, projectionWorkerRecipient, false)
			e := w.RunOnce(context.Background())
			if tc.deleteError != nil && !errors.Is(tc.deleteError, careeropenviking.ErrNotFound) || tc.observeError != nil {
				require.ErrorIs(t, e, careeropenviking.ErrUnavailable)
			} else {
				require.NoError(t, e)
			}
			require.Equal(t, 0, r.consumes)
			require.Equal(t, 0, remote.writes)
			require.Equal(t, 1, remote.deletes)
			require.Equal(t, tc.wantObserves, remote.observes)
			require.Equal(t, tc.wantAbsent, r.observation.AllAbsent)
			require.False(t, r.acknowledged)
		})
	}
}

func TestCareerProjectionWorkerDisabledWritesAndBudgetDenial(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		enabled, deny, sent   bool
		wantConsumes, wantObs int
	}{
		{name: "deployment write off"},
		{name: "budget denial", enabled: true, deny: true, wantConsumes: 1},
		{name: "reconcile still runs", sent: true, wantObs: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newProjectionWorkerRepo()
			r.denyBody = tc.deny
			if tc.sent {
				now := time.Now()
				r.row.SendStartedAt = &now
			}
			remote := &projectionWorkerRemote{}
			w := NewCareerProjectionWorker(r, remote, projectionWorkerRecipient, tc.enabled)
			require.NoError(t, w.RunOnce(context.Background()))
			require.Equal(t, 0, remote.writes)
			require.Equal(t, tc.wantConsumes, r.consumes)
			require.Equal(t, tc.wantObs, remote.observes)
		})
	}
}

func TestCareerProjectionWorkerUseUntilAndInvalidationCancelWrite(t *testing.T) {
	for _, invalidate := range []bool{false, true} {
		t.Run(map[bool]string{false: "use until deadline", true: "source or privacy retired"}[invalidate], func(t *testing.T) {
			r := newProjectionWorkerRepo()
			if !invalidate {
				r.row.UseUntil = time.Now().Add(100 * time.Millisecond)
			}
			remote := &projectionWorkerRemote{write: func(ctx context.Context, _ types.CareerScope, _ careeropenviking.Ref, _ *types.CareerMemorySnapshot) error {
				if invalidate {
					r.retire()
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(2 * time.Second):
					return errors.New("write did not cancel")
				}
			}}
			w := NewCareerProjectionWorker(r, remote, projectionWorkerRecipient, true)
			start := time.Now()
			e := w.RunOnce(context.Background())
			if invalidate {
				require.ErrorIs(t, e, context.Canceled)
			} else {
				require.ErrorIs(t, e, context.DeadlineExceeded)
			}
			require.Less(t, time.Since(start), 1500*time.Millisecond)
			require.Equal(t, 1, remote.writes)
			require.Equal(t, 1, r.finishes)
			require.NoError(t, r.finishContextError)
			require.False(t, r.acknowledged)
		})
	}
}

func TestCareerProjectionWorkerRejectsCallerAndMissingConfiguration(t *testing.T) {
	r := newProjectionWorkerRepo()
	w := NewCareerProjectionWorker(r, &projectionWorkerRemote{}, projectionWorkerRecipient, true)
	for _, ctx := range []context.Context{nil, types.WithPrincipal(context.Background(), types.Principal{Type: types.PrincipalWebUser, ID: "owner"}), context.WithValue(context.Background(), types.TenantIDContextKey, uint64(17))} {
		require.ErrorIs(t, w.RunOnce(ctx), types.ErrCareerForbidden)
		require.ErrorIs(t, w.Run(ctx), types.ErrCareerForbidden)
	}
	require.Zero(t, r.claims)
	for _, disabled := range []*CareerProjectionWorker{nil, NewCareerProjectionWorker(nil, &projectionWorkerRemote{}, projectionWorkerRecipient, true), NewCareerProjectionWorker(r, nil, projectionWorkerRecipient, true), NewCareerProjectionWorker(r, &projectionWorkerRemote{}, "not-a-digest", true)} {
		require.False(t, disabled.Configured())
		require.ErrorIs(t, disabled.RunOnce(context.Background()), careeropenviking.ErrUnavailable)
	}
}

func TestCareerProjectionWorkerLeaseDeadlineAndPrivateErrors(t *testing.T) {
	r := newProjectionWorkerRepo()
	r.leaseDuration = 1100 * time.Millisecond
	remote := &projectionWorkerRemote{write: func(call context.Context, _ types.CareerScope, _ careeropenviking.Ref, _ *types.CareerMemorySnapshot) error {
		deadline, ok := call.Deadline()
		require.True(t, ok)
		require.LessOrEqual(t, time.Until(deadline), 100*time.Millisecond)
		<-call.Done()
		return call.Err()
	}}
	w := NewCareerProjectionWorker(r, remote, projectionWorkerRecipient, true)
	require.ErrorIs(t, w.RunOnce(context.Background()), context.DeadlineExceeded)
	require.NoError(t, r.finishContextError)
	require.False(t, r.acknowledged)
	for _, failure := range []string{"work", "completion"} {
		r := newProjectionWorkerRepo()
		private := errors.New("SYNTHETIC_PRIVATE secret driver response")
		if failure == "work" {
			r.workError = private
		} else {
			r.finishError = private
		}
		w := NewCareerProjectionWorker(r, &projectionWorkerRemote{}, projectionWorkerRecipient, true)
		e := w.RunOnce(context.Background())
		require.ErrorIs(t, e, careeropenviking.ErrUnavailable)
		require.NotContains(t, e.Error(), "SYNTHETIC_PRIVATE")
	}
}

func TestCareerProjectionWorkerShutdownRetainsCompletionAndReleasesRun(t *testing.T) {
	r := newProjectionWorkerRepo()
	ctx, cancel := context.WithCancel(context.Background())
	received := make(chan struct{})
	remote := &projectionWorkerRemote{write: func(call context.Context, _ types.CareerScope, _ careeropenviking.Ref, _ *types.CareerMemorySnapshot) error {
		close(received)
		<-call.Done()
		return call.Err()
	}}
	w := NewCareerProjectionWorker(r, remote, projectionWorkerRecipient, true)
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case <-received:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not start")
	}
	require.True(t, w.Running())
	require.ErrorIs(t, w.Run(context.Background()), types.ErrCareerConflict)
	cancel()
	select {
	case e := <-done:
		require.ErrorIs(t, e, context.Canceled)
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not stop")
	}
	require.False(t, w.Running())
	require.Equal(t, 1, r.finishes)
	require.NoError(t, r.finishContextError)
}
