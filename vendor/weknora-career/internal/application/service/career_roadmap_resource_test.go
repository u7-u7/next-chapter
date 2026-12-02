package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type resourceRepoFake struct {
	interfaces.CareerRoadmapRepository
	mu    sync.Mutex
	owner types.CareerScope
	view  types.CareerRoadmapView
	calls int
	hook  func(context.Context, int, *types.CareerRoadmapView) (*types.CareerRoadmapView, error)
}

func (r *resourceRepoFake) Get(ctx context.Context, id string, revision int64) (*types.CareerRoadmapView, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, e
	}
	r.mu.Lock()
	r.calls++
	count, hook := r.calls, r.hook
	raw, e := json.Marshal(r.view)
	r.mu.Unlock()
	if e != nil {
		return nil, e
	}
	if scope != r.owner || id != r.view.ID {
		return nil, types.ErrCareerNotFound
	}
	if revision != 0 {
		return nil, errors.New("resource lookup must read latest")
	}
	var view types.CareerRoadmapView
	if e = json.Unmarshal(raw, &view); e != nil {
		return nil, e
	}
	if hook != nil {
		return hook(ctx, count, &view)
	}
	return &view, nil
}
func (r *resourceRepoFake) count() int { r.mu.Lock(); defer r.mu.Unlock(); return r.calls }
func (r *resourceRepoFake) setHook(h func(context.Context, int, *types.CareerRoadmapView) (*types.CareerRoadmapView, error)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hook = h
}

type resourceCheckerFake struct {
	calls atomic.Int32
	check func(context.Context, string) types.CareerRoadmapResourceProbe
}

func (c *resourceCheckerFake) Check(ctx context.Context, address string) types.CareerRoadmapResourceProbe {
	c.calls.Add(1)
	if c.check != nil {
		return c.check(ctx, address)
	}
	return resourceGoodProbe()
}
func resourceGoodProbe() types.CareerRoadmapResourceProbe {
	return types.CareerRoadmapResourceProbe{Status: "reachable", Method: "HEAD", HTTPStatus: 200, FinalOrigin: "https://example.com"}
}
func resourceFixture() (*resourceRepoFake, *resourceCheckerFake, context.Context, types.CareerRoadmapResourceCheckWrite) {
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: uuid.NewString()})
	scope, _ := types.CareerScopeFromContext(ctx)
	id, task := uuid.NewString(), uuid.NewString()
	view := types.CareerRoadmapView{CareerRoadmapSnapshot: types.CareerRoadmapSnapshot{ID: id, Revision: 3, CareerRoadmapPlanContent: types.CareerRoadmapPlanContent{Tasks: []types.CareerRoadmapTask{{ID: task, Resources: []types.CareerRoadmapResource{{Title: "saved task resource", URL: "https://example.com/task"}}}}, GenerationSeed: &types.CareerRoadmapGenerationSeed{Resources: []types.CareerRoadmapResource{{Title: "saved seed resource", URL: "https://example.com/seed"}}}}}}
	return &resourceRepoFake{owner: scope, view: view}, &resourceCheckerFake{}, ctx, types.CareerRoadmapResourceCheckWrite{ExpectedRevision: 3, ExplicitConfirm: true, Selection: types.CareerRoadmapResourceSelection{Kind: "task", TaskID: task, ResourceIndex: 0}}
}
func resourceService(r interfaces.CareerRoadmapRepository, c interfaces.CareerRoadmapResourceChecker) interfaces.CareerRoadmapResourceService {
	return NewCareerRoadmapResourceService(r, c, config.CareerRoadmapResourceConfig{Enabled: true})
}
func TestCareerRoadmapResourceCapabilitiesAuthorizeEvenWhenDisabled(t *testing.T) {
	r, c, ctx, in := resourceFixture()
	s := NewCareerRoadmapResourceService(r, c, config.CareerRoadmapResourceConfig{})
	v, e := s.Capabilities(ctx, r.view.ID, in.ExpectedRevision)
	require.NoError(t, e)
	require.False(t, v.Available)
	require.Equal(t, "disabled", v.Reason)
	require.Equal(t, 8, v.TimeoutSeconds)
	require.Equal(t, 3, v.MaxRedirects)
	require.Equal(t, "reachability_only", v.Scope)
	require.Equal(t, 1, r.count())
	require.Zero(t, c.calls.Load())
	_, e = s.Check(ctx, r.view.ID, in)
	require.ErrorIs(t, e, types.ErrCareerResourceCheckUnavailable)
	require.Equal(t, 2, r.count())
	require.Zero(t, c.calls.Load())
	r.setHook(func(context.Context, int, *types.CareerRoadmapView) (*types.CareerRoadmapView, error) {
		return nil, types.ErrCareerNotFound
	})
	_, e = s.Capabilities(ctx, r.view.ID, in.ExpectedRevision)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	for _, denied := range []context.Context{nil, context.Background(), types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{FullAccess: true})} {
		before := r.count()
		_, e = s.Capabilities(denied, r.view.ID, 3)
		require.Error(t, e)
		require.Equal(t, before, r.count())
	}
	r.setHook(nil)
	v, e = resourceService(r, c).Capabilities(ctx, r.view.ID, 3)
	require.NoError(t, e)
	require.True(t, v.Available)
	require.Empty(t, v.Reason)
	_, e = s.Capabilities(ctx, r.view.ID, 2)
	require.ErrorIs(t, e, types.ErrCareerConflict)
}
func TestCareerRoadmapResourceCanonicalSelectionsAndStatelessRepeat(t *testing.T) {
	for _, kind := range []string{"task", "generation_seed"} {
		t.Run(kind, func(t *testing.T) {
			r, c, ctx, in := resourceFixture()
			if kind == "generation_seed" {
				in.Selection.Kind = kind
				in.Selection.TaskID = ""
			}
			r.view.SourceState.Changed = true
			seen := []string{}
			c.check = func(network context.Context, address string) types.CareerRoadmapResourceProbe {
				deadline, ok := network.Deadline()
				require.True(t, ok)
				require.LessOrEqual(t, time.Until(deadline), 8*time.Second)
				seen = append(seen, address)
				return resourceGoodProbe()
			}
			s := resourceService(r, c)
			for i := 0; i < 2; i++ {
				result, e := s.Check(ctx, r.view.ID, in)
				require.NoError(t, e)
				require.Equal(t, in.Selection, result.Selection)
				require.EqualValues(t, 3, result.Revision)
				require.Equal(t, "reachability_only", result.Scope)
				require.WithinDuration(t, time.Now(), result.CheckedAt, time.Second)
				_, offset := result.CheckedAt.Zone()
				require.Zero(t, offset)
			}
			require.Equal(t, 4, r.count())
			require.EqualValues(t, 2, c.calls.Load())
			suffix := "task"
			if kind == "generation_seed" {
				suffix = "seed"
			}
			require.Equal(t, []string{"https://example.com/" + suffix, "https://example.com/" + suffix}, seen)
		})
	}
}
func TestCareerRoadmapResourceSelectionAndConfirmationRejectBeforeProbe(t *testing.T) {
	for _, change := range []func(*types.CareerRoadmapResourceCheckWrite){func(v *types.CareerRoadmapResourceCheckWrite) { v.ExplicitConfirm = false }, func(v *types.CareerRoadmapResourceCheckWrite) { v.ExpectedRevision = 0 }, func(v *types.CareerRoadmapResourceCheckWrite) { v.Selection.Kind = "url" }, func(v *types.CareerRoadmapResourceCheckWrite) { v.Selection.TaskID = "not-a-uuid" }, func(v *types.CareerRoadmapResourceCheckWrite) {
		v.Selection.TaskID = strings.ToUpper(v.Selection.TaskID)
	}, func(v *types.CareerRoadmapResourceCheckWrite) { v.Selection.ResourceIndex = -1 }, func(v *types.CareerRoadmapResourceCheckWrite) { v.Selection.ResourceIndex = 5 }, func(v *types.CareerRoadmapResourceCheckWrite) { v.Selection.Kind = "generation_seed" }} {
		r, c, ctx, in := resourceFixture()
		change(&in)
		_, e := resourceService(r, c).Check(ctx, r.view.ID, in)
		require.ErrorIs(t, e, types.ErrCareerRoadmapInvalid)
		require.Zero(t, c.calls.Load())
	}
	for _, kind := range []string{"task", "generation_seed"} {
		r, c, ctx, in := resourceFixture()
		in.Selection.ResourceIndex = 1
		if kind == "generation_seed" {
			in.Selection.Kind = kind
			in.Selection.TaskID = ""
		}
		_, e := resourceService(r, c).Check(ctx, r.view.ID, in)
		require.ErrorIs(t, e, types.ErrCareerRoadmapInvalid)
		require.Zero(t, c.calls.Load())
	}
}
func TestCareerRoadmapResourceBeforeAfterAuthorityAndRevisionFence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		before bool
		err    error
		mutate func(*types.CareerRoadmapView)
	}{
		{name: "before deleted", before: true, err: types.ErrCareerNotFound},
		{name: "after deleted", err: types.ErrCareerNotFound},
		{name: "after membership revoked", err: types.ErrCareerForbidden},
		{name: "after source inaccessible", err: types.ErrCareerConflict},
		{name: "concurrent edit", mutate: func(v *types.CareerRoadmapView) { v.Revision++ }},
		{name: "resource changed same revision", mutate: func(v *types.CareerRoadmapView) { v.Tasks[0].Resources[0].URL = "https://example.com/different" }},
		{name: "title changed same revision", mutate: func(v *types.CareerRoadmapView) { v.Tasks[0].Resources[0].Title = "changed" }},
		{name: "selection removed", mutate: func(v *types.CareerRoadmapView) { v.Tasks = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, c, ctx, in := resourceFixture()
			r.setHook(func(_ context.Context, count int, v *types.CareerRoadmapView) (*types.CareerRoadmapView, error) {
				if tc.before || count == 2 {
					if tc.err != nil {
						return nil, tc.err
					}
					tc.mutate(v)
				}
				return v, nil
			})
			result, e := resourceService(r, c).Check(ctx, r.view.ID, in)
			require.Nil(t, result)
			if tc.err != nil {
				require.ErrorIs(t, e, tc.err)
			} else {
				require.ErrorIs(t, e, types.ErrCareerConflict)
			}
			if tc.before {
				require.Zero(t, c.calls.Load())
			} else {
				require.EqualValues(t, 1, c.calls.Load())
			}
			r.setHook(nil)
			_, e = resourceService(r, c).Check(ctx, r.view.ID, in)
			require.NoError(t, e, "failed checks release the personal admission slot")
		})
	}
}
func TestCareerRoadmapResourceBadProbesAndSafeBoundedStatuses(t *testing.T) {
	for _, mutate := range []func(*types.CareerRoadmapResourceProbe){
		func(v *types.CareerRoadmapResourceProbe) { v.Status = "SYNTHETIC_PRIVATE raw provider error" }, func(v *types.CareerRoadmapResourceProbe) { v.Method = "POST" }, func(v *types.CareerRoadmapResourceProbe) { v.RedirectCount = 4 }, func(v *types.CareerRoadmapResourceProbe) { v.RedirectCount = -1 }, func(v *types.CareerRoadmapResourceProbe) { v.HTTPStatus = 600 }, func(v *types.CareerRoadmapResourceProbe) { v.HTTPStatus = 0 }, func(v *types.CareerRoadmapResourceProbe) { v.Method = "none" }, func(v *types.CareerRoadmapResourceProbe) { v.FinalOrigin = "https://user:secret@example.com" }, func(v *types.CareerRoadmapResourceProbe) { v.FinalOrigin = "https://example.com/private?token=secret" }, func(v *types.CareerRoadmapResourceProbe) { v.FinalOrigin = "https://127.0.0.1" }, func(v *types.CareerRoadmapResourceProbe) { v.FinalOrigin = "https://100.64.0.1" }, func(v *types.CareerRoadmapResourceProbe) { v.FinalOrigin = "https://:443" }, func(v *types.CareerRoadmapResourceProbe) { v.FinalOrigin = "https://example.com:8443" }, func(v *types.CareerRoadmapResourceProbe) { v.FinalOrigin = "https://example.com#" },
	} {
		r, c, ctx, in := resourceFixture()
		probe := resourceGoodProbe()
		mutate(&probe)
		c.check = func(context.Context, string) types.CareerRoadmapResourceProbe { return probe }
		v, e := resourceService(r, c).Check(ctx, r.view.ID, in)
		require.Nil(t, v)
		require.ErrorIs(t, e, types.ErrCareerResourceCheckUnavailable)
		require.NotContains(t, e.Error(), "SYNTHETIC_PRIVATE")
	}
	for _, probe := range []types.CareerRoadmapResourceProbe{
		{Status: "blocked", Method: "none"},
		{Status: "blocked", Method: "HEAD", HTTPStatus: 302, RedirectCount: 1, FinalOrigin: "https://example.com"},
		{Status: "timeout", Method: "GET", FinalOrigin: "https://example.com"},
		{Status: "network_error", Method: "HEAD", FinalOrigin: "https://example.com"},
		{Status: "access_restricted", Method: "HEAD", HTTPStatus: 451, FinalOrigin: "https://example.com"},
		{Status: "not_found", Method: "HEAD", HTTPStatus: 410, FinalOrigin: "https://example.com"},
		{Status: "redirect_limit", Method: "HEAD", HTTPStatus: 301, RedirectCount: 3, FinalOrigin: "https://example.com"},
	} {
		r, c, ctx, in := resourceFixture()
		c.check = func(context.Context, string) types.CareerRoadmapResourceProbe { return probe }
		v, e := resourceService(r, c).Check(ctx, r.view.ID, in)
		require.NoError(t, e)
		require.Equal(t, probe, v.CareerRoadmapResourceProbe)
		require.Equal(t, 2, r.count())
	}
}
func TestCareerRoadmapResourcePersonalAdmissionAcrossServiceInstances(t *testing.T) {
	r, c, ctx, in := resourceFixture()
	entered, release := make(chan struct{}), make(chan struct{})
	c.check = func(network context.Context, _ string) types.CareerRoadmapResourceProbe {
		close(entered)
		select {
		case <-release:
		case <-network.Done():
		}
		return resourceGoodProbe()
	}
	done := make(chan error, 1)
	go func() { _, e := resourceService(r, c).Check(ctx, r.view.ID, in); done <- e }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("first check did not start")
	}
	_, e := resourceService(r, &resourceCheckerFake{}).Check(ctx, r.view.ID, in)
	require.ErrorIs(t, e, types.ErrCareerResourceCheckBusy)
	// Same subject in another independently authorized tenant is another scope.
	otherRepo, otherChecker, _, otherIn := resourceFixture()
	principal, _ := types.PrincipalFromContext(ctx)
	otherCtx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(12)), principal)
	otherRepo.owner, _ = types.CareerScopeFromContext(otherCtx)
	_, e = resourceService(otherRepo, otherChecker).Check(otherCtx, otherRepo.view.ID, otherIn)
	require.NoError(t, e)
	close(release)
	select {
	case e = <-done:
		require.NoError(t, e)
	case <-time.After(time.Second):
		t.Fatal("first check did not finish")
	}
	_, e = resourceService(r, &resourceCheckerFake{}).Check(ctx, r.view.ID, in)
	require.NoError(t, e)
}
func TestCareerRoadmapResourceProcessAdmissionEightNoQueue(t *testing.T) {
	release, entered := make(chan struct{}), make(chan struct{}, 8)
	done := make(chan error, 8)
	for i := 0; i < 8; i++ {
		r, c, ctx, in := resourceFixture()
		c.check = func(network context.Context, _ string) types.CareerRoadmapResourceProbe {
			entered <- struct{}{}
			select {
			case <-release:
			case <-network.Done():
			}
			return resourceGoodProbe()
		}
		go func() { _, e := resourceService(r, c).Check(ctx, r.view.ID, in); done <- e }()
	}
	for i := 0; i < 8; i++ {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("global slots did not start")
		}
	}
	r, c, ctx, in := resourceFixture()
	_, e := resourceService(r, c).Check(ctx, r.view.ID, in)
	require.ErrorIs(t, e, types.ErrCareerResourceCheckBusy)
	require.Zero(t, c.calls.Load())
	close(release)
	for i := 0; i < 8; i++ {
		select {
		case e = <-done:
			require.NoError(t, e)
		case <-time.After(time.Second):
			t.Fatal("global slot did not release")
		}
	}
	_, e = resourceService(r, c).Check(ctx, r.view.ID, in)
	require.NoError(t, e)
}
func TestCareerRoadmapResourceCancellationAndTimeoutPreserveFinalAuthorization(t *testing.T) {
	r, c, base, in := resourceFixture()
	ctx, cancel := context.WithCancel(base)
	entered := make(chan struct{})
	c.check = func(network context.Context, _ string) types.CareerRoadmapResourceProbe {
		close(entered)
		<-network.Done()
		return types.CareerRoadmapResourceProbe{Status: "cancelled", Method: "HEAD", FinalOrigin: "https://example.com"}
	}
	done := make(chan error, 1)
	go func() {
		v, e := resourceService(r, c).Check(ctx, r.view.ID, in)
		if v != nil {
			done <- errors.New("cancelled result published")
			return
		}
		done <- e
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("checker did not start")
	}
	cancel()
	select {
	case e := <-done:
		require.ErrorIs(t, e, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("caller cancellation did not stop check")
	}
	require.Equal(t, 1, r.count())
	// A network timeout is a bounded fact; the still-live overall context must
	// separately authorize it before it reaches the owner.
	r, c, ctx, in = resourceFixture()
	c.check = func(context.Context, string) types.CareerRoadmapResourceProbe {
		return types.CareerRoadmapResourceProbe{Status: "timeout", Method: "HEAD", FinalOrigin: "https://example.com"}
	}
	r.setHook(func(call context.Context, count int, v *types.CareerRoadmapView) (*types.CareerRoadmapView, error) {
		deadline, ok := call.Deadline()
		require.True(t, ok)
		require.LessOrEqual(t, time.Until(deadline), 10*time.Second)
		require.NoError(t, call.Err())
		return v, nil
	})
	v, e := resourceService(r, c).Check(ctx, r.view.ID, in)
	require.NoError(t, e)
	require.Equal(t, "timeout", v.Status)
	require.Equal(t, 2, r.count())
	r.setHook(func(call context.Context, count int, v *types.CareerRoadmapView) (*types.CareerRoadmapView, error) {
		if count >= 4 {
			return nil, types.ErrCareerForbidden
		}
		return v, nil
	})
	v, e = resourceService(r, c).Check(ctx, r.view.ID, in)
	require.Nil(t, v)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	r, c, base, in = resourceFixture()
	r.setHook(func(call context.Context, _ int, _ *types.CareerRoadmapView) (*types.CareerRoadmapView, error) {
		<-call.Done()
		return nil, call.Err()
	})
	ctx, stop := context.WithTimeout(base, 20*time.Millisecond)
	defer stop()
	_, e = resourceService(r, c).Check(ctx, r.view.ID, in)
	require.ErrorIs(t, e, context.DeadlineExceeded)
	require.Zero(t, c.calls.Load())
}
