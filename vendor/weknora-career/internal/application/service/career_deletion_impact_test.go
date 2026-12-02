package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

type deletionRepoDouble struct {
	calls, getCalls int
	created         types.CareerDeletionPreviewCreate
	applied         types.CareerDeletionApply
}

func (r *deletionRepoDouble) Preview(_ context.Context, in types.CareerDeletionPreviewCreate) (*types.CareerDeletionImpactPreview, error) {
	r.calls++
	r.created = in
	return &types.CareerDeletionImpactPreview{Target: in.Target}, nil
}
func (r *deletionRepoDouble) GetPreview(context.Context, string) (*types.CareerDeletionImpactPreview, error) {
	r.getCalls++
	return nil, types.ErrCareerNotFound
}
func (r *deletionRepoDouble) Apply(_ context.Context, in types.CareerDeletionApply) (*types.CareerDeletionResult, error) {
	r.calls++
	r.applied = in
	return &types.CareerDeletionResult{Deleted: true, DatabaseState: "db_absence_verified", ExternalDeliveryState: "not_recalled"}, nil
}
func TestCareerDeletionImpactServicePreservesOperationAndRecoveryOrder(t *testing.T) {
	_, ctx, _ := compositionFixture()
	r := &deletionRepoDouble{}
	s := NewCareerDeletionImpactService(r)
	target := types.CareerDeletionTarget{Kind: "memory", ID: uuid.NewString(), ExpectedRevision: 3, Operation: "reject"}
	_, e := s.Preview(ctx, types.CareerDeletionPreviewWrite{Target: target})
	require.NoError(t, e)
	require.Equal(t, target, r.created.Target)
	require.False(t, r.created.Now.IsZero())
	key := uuid.NewString()
	id := uuid.NewString()
	out, e := s.Apply(ctx, id, types.CareerDeletionApplyWrite{ExpectedDigest: strings.Repeat("a", 64), ExplicitCascadeConsent: true, IdempotencyKey: key})
	require.NoError(t, e)
	require.True(t, out.Deleted)
	require.Zero(t, r.getCalls)
	require.Equal(t, id, r.applied.PreviewID)
	require.NotEqual(t, key, r.applied.RequestKey)
	require.Len(t, r.applied.RequestKey, 64)
}
func TestCareerDeletionImpactServiceRejectsUnscopedAndUnapprovedBeforeRepository(t *testing.T) {
	_, ctx, _ := compositionFixture()
	r := &deletionRepoDouble{}
	s := NewCareerDeletionImpactService(r)
	id := uuid.NewString()
	for _, target := range []types.CareerDeletionTarget{{Kind: "memory", ID: id, ExpectedRevision: 0, Operation: "delete"}, {Kind: "job", ID: id, ExpectedRevision: 1, Operation: "reject"}, {Kind: "owner", ID: id, ExpectedRevision: 1, Operation: "delete"}} {
		_, e := s.Preview(ctx, types.CareerDeletionPreviewWrite{Target: target})
		require.Error(t, e)
	}
	for _, in := range []types.CareerDeletionApplyWrite{{ExpectedDigest: strings.Repeat("a", 64), ExplicitCascadeConsent: false, IdempotencyKey: uuid.NewString()}, {ExpectedDigest: strings.Repeat("A", 64), ExplicitCascadeConsent: true, IdempotencyKey: uuid.NewString()}, {ExpectedDigest: strings.Repeat("a", 64), ExplicitCascadeConsent: true, IdempotencyKey: "fake"}} {
		_, e := s.Apply(ctx, id, in)
		require.Error(t, e)
	}
	for _, bad := range []context.Context{context.Background(), types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{FullAccess: true})} {
		_, e := s.GetPreview(bad, id)
		require.Error(t, e)
		_, e = s.Preview(bad, types.CareerDeletionPreviewWrite{Target: types.CareerDeletionTarget{Kind: "memory", ID: id, ExpectedRevision: 1, Operation: "delete"}})
		require.Error(t, e)
		_, e = s.Apply(bad, id, types.CareerDeletionApplyWrite{ExpectedDigest: strings.Repeat("a", 64), ExplicitCascadeConsent: true, IdempotencyKey: uuid.NewString()})
		require.Error(t, e)
	}
	require.Zero(t, r.calls)
	require.Zero(t, r.getCalls)
}
