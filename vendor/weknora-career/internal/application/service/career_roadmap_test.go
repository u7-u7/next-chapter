package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
)

type roadmapRepoDouble struct {
	interfaces.CareerRoadmapRepository
	calls   int
	created types.CareerRoadmapCreate
	deleted types.CareerRoadmapDelete
}

func (r *roadmapRepoDouble) Create(_ context.Context, in types.CareerRoadmapCreate) (*types.CareerRoadmapView, error) {
	r.calls++
	r.created = in
	return &types.CareerRoadmapView{}, nil
}
func (r *roadmapRepoDouble) Preview(context.Context, string, types.CareerRoadmapPreviewWrite) (*types.CareerRoadmapPreview, error) {
	r.calls++
	return &types.CareerRoadmapPreview{}, nil
}
func (r *roadmapRepoDouble) Delete(_ context.Context, _ string, in types.CareerRoadmapDelete) error {
	r.calls++
	r.deleted = in
	return nil
}
func TestCareerRoadmapServicePrivateIdentityAndTrustedKey(t *testing.T) {
	_, ctx, _ := compositionFixture()
	repo := &roadmapRepoDouble{}
	s := NewCareerRoadmapService(repo)
	key := uuid.NewString()
	in := types.CareerRoadmapCreateWrite{CareerRoadmapPlanContent: types.CareerRoadmapPlanContent{ConfirmedGoal: types.CareerRoadmapGoal{Title: "用户自报目标", UserConfirmed: true}}, ExplicitConfirm: true, IdempotencyKey: key}
	for _, denied := range []context.Context{context.Background(), types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{FullAccess: true})} {
		_, e := s.Create(denied, in)
		require.Error(t, e)
	}
	require.Zero(t, repo.calls)
	in.ExplicitConfirm = false
	_, e := s.Create(ctx, in)
	require.ErrorIs(t, e, types.ErrCareerRoadmapInvalid)
	in.ExplicitConfirm = true
	for _, bad := range []string{"bad", uuid.Nil.String(), "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA"} {
		in.IdempotencyKey = bad
		_, e = s.Create(ctx, in)
		require.ErrorIs(t, e, types.ErrCareerRoadmapInvalid)
	}
	in.IdempotencyKey = key
	_, e = s.Create(ctx, in)
	require.NoError(t, e)
	require.Equal(t, 1, repo.calls)
	require.Len(t, repo.created.RequestKey, 64)
	require.NotEqual(t, key, repo.created.RequestKey)
	require.Equal(t, in.ConfirmedGoal.Title, repo.created.Content.ConfirmedGoal.Title)
	require.False(t, repo.created.Now.IsZero())
}
func TestCareerRoadmapServicePreviewIsReadOnlyAndDeleteCarriesOpaqueKey(t *testing.T) {
	_, ctx, _ := compositionFixture()
	repo := &roadmapRepoDouble{}
	s := NewCareerRoadmapService(repo)
	id := uuid.NewString()
	_, e := s.Preview(ctx, id, types.CareerRoadmapPreviewWrite{ExpectedRevision: 1, WindowStart: "2026-10-30", DailyCapacityMinutes: 60})
	require.NoError(t, e)
	require.Equal(t, 1, repo.calls)
	_, e = s.Preview(ctx, id, types.CareerRoadmapPreviewWrite{ExpectedRevision: 0})
	require.ErrorIs(t, e, types.ErrCareerRoadmapInvalid)
	require.Equal(t, 1, repo.calls)
	key := uuid.NewString()
	e = s.Delete(ctx, id, types.CareerRoadmapDeleteWrite{ExpectedRevision: 5, IdempotencyKey: key})
	require.NoError(t, e)
	require.Len(t, repo.deleted.RequestKey, 64)
	require.NotEqual(t, key, repo.deleted.RequestKey)
	require.EqualValues(t, 5, repo.deleted.ExpectedRevision)
	_, _, e = s.List(ctx, 101, 0)
	require.ErrorIs(t, e, types.ErrCareerRoadmapInvalid)
	_, e = s.Get(ctx, id, -1)
	require.ErrorIs(t, e, types.ErrCareerRoadmapInvalid)
}
