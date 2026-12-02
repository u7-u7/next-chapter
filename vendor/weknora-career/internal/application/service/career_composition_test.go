package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
)

type compositionRepoDouble struct {
	src                              *types.CareerMatchSources
	current                          *types.CareerComposition
	err                              error
	creates, reviews, deletes, reads int
	key                              string
}

func (r *compositionRepoDouble) Sources(context.Context, string, int, string, int) (*types.CareerMatchSources, error) {
	r.reads++
	return r.src, r.err
}
func (r *compositionRepoDouble) Create(_ context.Context, v types.CareerCompositionCreate) (*types.CareerComposition, error) {
	r.creates++
	r.key = v.IdempotencyKey
	r.current = &types.CareerComposition{ID: uuid.NewString(), Basis: v.Basis, Revision: 1}
	return r.current, r.err
}
func (r *compositionRepoDouble) Get(context.Context, string, int) (*types.CareerComposition, error) {
	r.reads++
	return r.current, r.err
}
func (r *compositionRepoDouble) List(context.Context, int, int) ([]*types.CareerCompositionSummary, int64, error) {
	r.reads++
	return []*types.CareerCompositionSummary{}, 0, r.err
}
func (r *compositionRepoDouble) Revisions(context.Context, string, int, int) ([]*types.CareerCompositionRevisionSummary, int64, error) {
	r.reads++
	return []*types.CareerCompositionRevisionSummary{}, 0, r.err
}
func (r *compositionRepoDouble) Delete(context.Context, string, int) error { r.deletes++; return r.err }
func compositionFixture() (*compositionRepoDouble, context.Context, types.CareerCompositionCreateWrite) {
	mk := func(kind string) *types.CareerStructure {
		return &types.CareerStructure{ID: uuid.NewString(), Revision: 2, Basis: types.CareerStructureBasis{DocumentID: uuid.NewString(), VersionID: uuid.NewString(), DocumentKind: kind, SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion, SourceSHA256: "source", TextSHA256: "text"}}
	}
	resume, job := mk(types.CareerResume), mk(types.CareerJob)
	resume.Claims = []types.CareerStructureClaim{{ID: uuid.NewString(), Kind: "skill", Status: "confirmed"}, {ID: uuid.NewString(), Kind: "project", Status: "proposed"}}
	job.Claims = []types.CareerStructureClaim{{ID: uuid.NewString(), Kind: "jd_requirement", Status: "confirmed"}, {ID: uuid.NewString(), Kind: "jd_requirement", Status: "proposed"}}
	r := &compositionRepoDouble{src: &types.CareerMatchSources{Resume: resume, Job: job, ResumeCurrentRevision: 2, JobCurrentRevision: 2}}
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	in := types.CareerCompositionCreateWrite{ResumeStructureID: resume.ID, ResumeRevision: 2, JobStructureID: job.ID, JobRevision: 2, IdempotencyKey: uuid.NewString()}
	return r, ctx, in
}
func TestCareerCompositionServiceScopeLimitsAndRevocation(t *testing.T) {
	r, ctx, in := compositionFixture()
	s := NewCareerCompositionService(r)
	_, err := s.Create(context.Background(), in)
	require.Error(t, err)
	require.Zero(t, r.reads)
	in.ResumeRevision = 0
	_, err = s.Create(ctx, in)
	require.ErrorIs(t, err, types.ErrCareerCompositionInvalid)
	require.Zero(t, r.reads)
	_, _, err = s.List(ctx, 101, 0)
	require.ErrorIs(t, err, types.ErrCareerCompositionInvalid)
	require.Zero(t, r.reads)
	require.ErrorIs(t, s.Delete(ctx, uuid.NewString(), 0), types.ErrCareerCompositionInvalid)
	require.Zero(t, r.deletes)
	in.ResumeRevision = 2
	r.err = types.ErrCareerForbidden
	_, err = s.Create(ctx, in)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	require.Zero(t, r.creates)
}

func TestCareerCompositionServiceBaselinePinsAndNoGeneration(t *testing.T) {
	r, ctx, in := compositionFixture()
	s := NewCareerCompositionService(r)
	v, err := s.Create(ctx, in)
	require.NoError(t, err)
	require.False(t, v.GenerationAvailable)
	require.False(t, v.ExportAvailable)
	require.Len(t, r.key, 64)
	require.NotEqual(t, in.IdempotencyKey, r.key)
	require.Equal(t, in.ResumeStructureID, v.Basis.Resume.StructureID)
	r.src.Resume.Revision++
	_, err = s.Create(ctx, in)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	require.Equal(t, 1, r.creates)
	_, err = s.Get(ctx, "not-an-id", 0)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	r.src = nil
	_, err = s.Create(ctx, in)
	require.ErrorIs(t, err, types.ErrCareerCompositionInvalid)
}

func (r *compositionRepoDouble) Review(_ context.Context, _ string, revision int, blocks []types.CareerCompositionBlock) (*types.CareerComposition, error) {
	r.reviews++
	return &types.CareerComposition{Revision: revision + 1, BoundaryReview: &types.CareerCompositionBoundaryReview{Blocks: blocks}}, r.err
}
func TestCareerCompositionServiceExplicitBoundaryOnly(t *testing.T) {
	r, ctx, _ := compositionFixture()
	s := NewCareerCompositionService(r)
	id := uuid.NewString()
	in := types.CareerCompositionReviewWrite{ExpectedRevision: 1, Blocks: []types.CareerCompositionBlock{{ID: uuid.NewString(), GroupIDs: []string{uuid.NewString()}}}}
	_, err := s.Review(context.Background(), id, in)
	require.Error(t, err)
	require.Zero(t, r.reviews)
	bad := in
	bad.ExpectedRevision = 0
	_, err = s.Review(ctx, id, bad)
	require.ErrorIs(t, err, types.ErrCareerCompositionInvalid)
	require.Zero(t, r.reviews)
	bad = in
	bad.Blocks = nil
	_, err = s.Review(ctx, id, bad)
	require.ErrorIs(t, err, types.ErrCareerCompositionInvalid)
	v, err := s.Review(ctx, id, in)
	require.NoError(t, err)
	require.False(t, v.GenerationAvailable)
	require.False(t, v.ExportAvailable)
	require.False(t, v.BoundaryReview.Blocks[0].Confirmed)
	require.False(t, v.BoundaryReview.Blocks[0].Movable)
	r.err = types.ErrCareerConflict
	_, err = s.Review(ctx, id, in)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	r.err = types.ErrCareerNotFound
	_, err = s.Review(ctx, id, in)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
}
