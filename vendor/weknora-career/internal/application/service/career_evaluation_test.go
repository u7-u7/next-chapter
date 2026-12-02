package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
)

type evaluationRepoDouble struct {
	interfaces.CareerEvaluationRepository
	calls       int
	created     types.CareerEvaluationDatasetCreate
	observation types.CareerEvaluationObservationCreate
}

func (r *evaluationRepoDouble) Create(_ context.Context, in types.CareerEvaluationDatasetCreate) (*types.CareerEvaluationDatasetView, error) {
	r.calls++
	r.created = in
	return &types.CareerEvaluationDatasetView{}, nil
}
func (r *evaluationRepoDouble) ImportObservation(_ context.Context, _ string, in types.CareerEvaluationObservationCreate) (*types.CareerEvaluationObservationView, error) {
	r.calls++
	r.observation = in
	return &types.CareerEvaluationObservationView{}, nil
}
func TestCareerEvaluationServicePrivateIdentityAndExplicitManualImport(t *testing.T) {
	_, ctx, _ := compositionFixture()
	repo := &evaluationRepoDouble{}
	s := NewCareerEvaluationService(repo)
	key := uuid.NewString()
	in := types.CareerEvaluationDatasetCreateWrite{CareerEvaluationDatasetContent: types.CareerEvaluationDatasetContent{Title: "人工数据集"}, ExplicitConfirm: true, IdempotencyKey: key}
	for _, denied := range []context.Context{context.Background(), types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{FullAccess: true})} {
		_, e := s.Create(denied, in)
		require.Error(t, e)
	}
	require.Zero(t, repo.calls)
	in.ExplicitConfirm = false
	_, e := s.Create(ctx, in)
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
	in.ExplicitConfirm = true
	in.IdempotencyKey = "bad"
	_, e = s.Create(ctx, in)
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
	in.IdempotencyKey = key
	_, e = s.Create(ctx, in)
	require.NoError(t, e)
	require.Len(t, repo.created.RequestKey, 64)
	require.NotEqual(t, key, repo.created.RequestKey)
	require.False(t, repo.created.Now.IsZero())
	observation := types.CareerEvaluationObservationWrite{CareerEvaluationObservationContent: types.CareerEvaluationObservationContent{DatasetRevision: 1, K: 3, ProviderLabel: "unverified text"}, IdempotencyKey: uuid.NewString()}
	_, e = s.ImportObservation(ctx, uuid.NewString(), observation)
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
	observation.ExplicitConfirm = true
	_, e = s.ImportObservation(ctx, uuid.NewString(), observation)
	require.NoError(t, e)
	require.Equal(t, "unverified text", repo.observation.Content.ProviderLabel)
	require.False(t, repo.observation.Now.IsZero())
}
func TestCareerEvaluationServiceCanonicalIDsAndRevisionBounds(t *testing.T) {
	_, ctx, _ := compositionFixture()
	s := NewCareerEvaluationService(&evaluationRepoDouble{})
	id := uuid.NewString()
	_, e := s.Get(ctx, id, 101)
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
	_, e = s.GetObservation(ctx, id, "invalid")
	require.Error(t, e)
	_, _, e = s.ListObservations(ctx, id, 101, 0)
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
	e = s.Delete(ctx, id, types.CareerEvaluationDatasetDeleteWrite{ExpectedRevision: 0, IdempotencyKey: uuid.NewString()})
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
}
