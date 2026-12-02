package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

type memoryRepoDouble struct {
	interfaces.CareerMemoryRepository
	calls     int
	created   types.CareerMemoryCreate
	confirmed types.CareerMemoryConfirm
}

func (r *memoryRepoDouble) Create(_ context.Context, in types.CareerMemoryCreate) (*types.CareerMemoryView, error) {
	r.calls++
	r.created = in
	return &types.CareerMemoryView{}, nil
}
func (r *memoryRepoDouble) Confirm(_ context.Context, _ string, in types.CareerMemoryConfirm) (*types.CareerMemoryView, error) {
	r.calls++
	r.confirmed = in
	return &types.CareerMemoryView{}, nil
}
func TestCareerMemoryServicePrivateIdentityAndKey(t *testing.T) {
	_, ctx, _ := compositionFixture()
	repo := &memoryRepoDouble{}
	s := NewCareerMemoryService(repo)
	key := uuid.NewString()
	in := types.CareerMemoryCreateWrite{CareerMemoryContent: types.CareerMemoryContent{Kind: "profile", Content: "我的职业目标是后端工程师"}, SourceRefs: []types.CareerMemorySourceRef{}, IdempotencyKey: key}
	for _, denied := range []context.Context{context.Background(), types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{FullAccess: true})} {
		_, e := s.Create(denied, in)
		require.Error(t, e)
	}
	require.Zero(t, repo.calls)
	for _, bad := range []string{"bad", uuid.Nil.String(), "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA"} {
		in.IdempotencyKey = bad
		_, e := s.Create(ctx, in)
		require.ErrorIs(t, e, types.ErrCareerMemoryInvalid)
	}
	in.IdempotencyKey = key
	_, e := s.Create(ctx, in)
	require.NoError(t, e)
	require.Equal(t, 1, repo.calls)
	require.Len(t, repo.created.RequestKey, 64)
	require.NotEqual(t, key, repo.created.RequestKey)
	require.Equal(t, in.Content, repo.created.Content)
	require.False(t, repo.created.Now.IsZero())
}
func TestCareerMemoryConfirmRequiresExplicitCurrentRevision(t *testing.T) {
	_, ctx, _ := compositionFixture()
	repo := &memoryRepoDouble{}
	s := NewCareerMemoryService(repo)
	id := uuid.NewString()
	in := types.CareerMemoryConfirmWrite{ExpectedRevision: 1, IdempotencyKey: uuid.NewString()}
	_, e := s.Confirm(ctx, id, in)
	require.ErrorIs(t, e, types.ErrCareerMemoryInvalid)
	require.Zero(t, repo.calls)
	in.ExplicitConfirm = true
	in.ExpectedRevision = 0
	_, e = s.Confirm(ctx, id, in)
	require.ErrorIs(t, e, types.ErrCareerMemoryInvalid)
	in.ExpectedRevision = 1
	_, e = s.Confirm(ctx, id, in)
	require.NoError(t, e)
	require.True(t, repo.confirmed.ExplicitConfirm)
	require.EqualValues(t, 1, repo.confirmed.ExpectedRevision)
	_, _, e = s.List(ctx, 101, 0)
	require.ErrorIs(t, e, types.ErrCareerMemoryInvalid)
	_, e = s.Get(ctx, id, 101)
	require.ErrorIs(t, e, types.ErrCareerMemoryInvalid)
}

func TestCareerMemoryServiceUsagePolicyDetachedAndAbsoluteUTC(t *testing.T) {
	_, ctx, _ := compositionFixture()
	repo := &memoryRepoDouble{}
	svc := NewCareerMemoryService(repo)
	until := time.Date(2026, 11, 7, 8, 0, 0, 0, time.FixedZone("test-client", 8*60*60))
	policy := &types.CareerMemoryUsagePolicy{Purposes: []string{"interview_practice"}, UseUntil: until}
	in := types.CareerMemoryConfirmWrite{ExpectedRevision: 1, ExplicitConfirm: true, IdempotencyKey: uuid.NewString(), UsagePolicy: policy}
	_, e := svc.Confirm(ctx, uuid.NewString(), in)
	require.NoError(t, e)
	require.Equal(t, until.UTC(), repo.confirmed.UsagePolicy.UseUntil)
	policy.Purposes[0] = "forged"
	require.Equal(t, []string{"interview_practice"}, repo.confirmed.UsagePolicy.Purposes)
	before := repo.calls
	_, e = svc.Confirm(ctx, uuid.NewString(), in)
	require.ErrorIs(t, e, types.ErrCareerMemoryInvalid)
	require.Equal(t, before, repo.calls)
	in.UsagePolicy = nil
	_, e = svc.Confirm(ctx, uuid.NewString(), in)
	require.NoError(t, e)
	require.Nil(t, repo.confirmed.UsagePolicy)
}
