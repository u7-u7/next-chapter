package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
)

type generationHistoryRepoDouble struct {
	interfaces.CareerGenerationRepository
	calls         int
	id            string
	limit, offset int
}

func (r *generationHistoryRepoDouble) List(_ context.Context, id string, limit, offset int, operations ...string) ([]*types.CareerGenerationRun, int64, error) {
	r.calls++
	r.id = id
	r.limit = limit
	r.offset = offset
	return []*types.CareerGenerationRun{{ID: uuid.NewString(), CompositionID: id, BoundaryRevision: 2, Status: "unknown", DeliveryMayHaveOccurred: true}}, 21, nil
}
func TestCareerGenerationHistoryServiceReadOnlyScopeAndPaging(t *testing.T) {
	_, ctx, _ := compositionFixture()
	repo := &generationHistoryRepoDouble{}
	s := NewCareerGenerationHistoryService(repo)
	id := uuid.NewString()
	for _, c := range []context.Context{context.Background(), types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{FullAccess: true})} {
		_, _, err := s.List(c, id, 20, 0)
		require.Error(t, err)
	}
	for _, paging := range [][2]int{{0, 0}, {101, 0}, {20, -1}, {20, 10001}} {
		_, _, err := s.List(ctx, id, paging[0], paging[1])
		require.Error(t, err)
	}
	_, _, err := s.List(ctx, "not-uuid", 20, 0)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	require.Zero(t, repo.calls)
	rows, total, err := s.List(ctx, id, 20, 20)
	require.NoError(t, err)
	require.Equal(t, int64(21), total)
	require.Len(t, rows, 1)
	require.True(t, rows[0].DeliveryMayHaveOccurred)
	require.Equal(t, 1, repo.calls)
	require.Equal(t, 20, repo.offset)
	// Embedded repo write methods have no implementation; any accidental dispatch
	// or mutation by this service would panic. Only List may be reached.
}
