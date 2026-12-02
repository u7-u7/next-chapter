package repository

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"os"
	"sync"
	"testing"
)

type compositionFixture struct {
	*matchFixture
	compositions interfaces.CareerCompositionRepository
}

func compositionPG(t *testing.T, legacy ...bool) *compositionFixture {
	t.Helper()
	f := matchPG(t, legacy...)
	if careerLegacyFixture(legacy) {
		up, e := os.ReadFile("../../../migrations/versioned/000140_career_compositions.up.sql")
		require.NoError(t, e)
		require.NoError(t, f.db.Exec(string(up)).Error)
		up, e = os.ReadFile("../../../migrations/versioned/000141_career_composition_boundaries.up.sql")
		require.NoError(t, e)
		require.NoError(t, f.db.Exec(string(up)).Error)
	}
	return &compositionFixture{f, NewCareerCompositionRepository(f.db)}
}
func (f *compositionFixture) command(t *testing.T, ctx context.Context) (*types.CareerMatchSources, types.CareerCompositionCreate) {
	s, c := f.pair(t, ctx)
	return s, types.CareerCompositionCreate{Basis: c.Basis, IdempotencyKey: c.IdempotencyKey}
}
func TestCareerCompositionPostgresBaselineIsolationDeletion(t *testing.T) {
	f := compositionPG(t)
	ctx := careerRepoContext(11, "alice")
	s, cmd := f.command(t, ctx)
	created, e := f.compositions.Create(ctx, cmd)
	require.NoError(t, e)
	require.Equal(t, "baseline", created.Stage)
	require.False(t, created.GenerationAvailable)
	require.False(t, created.ExportAvailable)
	require.Equal(t, created.BeforeOrder, created.AfterOrder)
	for _, group := range created.Groups {
		require.False(t, group.Eligible)
	}
	require.Equal(t, s.Resume.Claims[0], created.Groups[0].Members[0])
	loaded, e := f.compositions.Get(ctx, created.ID, 0)
	require.NoError(t, e)
	require.Equal(t, created, loaded)
	replay, e := f.compositions.Create(ctx, cmd)
	require.NoError(t, e)
	require.Equal(t, created, replay)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = f.compositions.Get(other, created.ID, 0)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		require.ErrorIs(t, f.compositions.Delete(other, created.ID, 1), types.ErrCareerNotFound)
	}
	rows, total, e := f.compositions.List(ctx, 20, 0)
	require.NoError(t, e)
	require.Len(t, rows, 1)
	require.EqualValues(t, 1, total)
	revs, total, e := f.compositions.Revisions(ctx, created.ID, 20, 0)
	require.NoError(t, e)
	require.Len(t, revs, 1)
	require.EqualValues(t, 1, total)
	require.ErrorIs(t, f.compositions.Delete(ctx, created.ID, 2), types.ErrCareerConflict)
	require.NoError(t, f.compositions.Delete(ctx, created.ID, 1))
	_, e = f.compositions.Create(ctx, cmd)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	var receipt types.CareerCompositionReceipt
	require.NoError(t, f.db.Take(&receipt, "request_key=?", cmd.IdempotencyKey).Error)
	require.Nil(t, receipt.CompositionID)
	require.Empty(t, receipt.Fingerprint)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerCompositionSnapshot{}).Count(&count).Error)
	require.Zero(t, count)
}
func TestCareerCompositionPostgresHistoricalSourceAndRevocation(t *testing.T) {
	f := compositionPG(t)
	ctx := careerRepoContext(11, "alice")
	s, cmd := f.command(t, ctx)
	created, e := f.compositions.Create(ctx, cmd)
	require.NoError(t, e)
	claims := append([]types.CareerStructureClaim{}, s.Resume.Claims...)
	claims[0].Status = "rejected"
	_, e = f.structures.Review(ctx, s.Resume.ID, 1, claims, nil)
	require.NoError(t, e)
	historical, e := f.compositions.Get(ctx, created.ID, 1)
	require.NoError(t, e)
	require.True(t, historical.ReviewState.ResumeChanged)
	require.Equal(t, "confirmed", historical.Groups[0].Members[0].Status)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE user_id='alice' AND tenant_id=11").Error)
	_, e = f.compositions.Get(ctx, created.ID, 0)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	_, _, e = f.compositions.List(ctx, 20, 0)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
}
func TestCareerCompositionPostgresConcurrentReplaySourceCascadeAndForgery(t *testing.T) {
	f := compositionPG(t)
	ctx := careerRepoContext(11, "alice")
	s, cmd := f.command(t, ctx)
	parallel := NewCareerCompositionRepository(structureParallel(t, f.structureFixture))
	var wg sync.WaitGroup
	ids := make(chan string, 2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, e := parallel.Create(ctx, cmd)
			errs <- e
			if e == nil {
				ids <- v.ID
			}
		}()
	}
	wg.Wait()
	close(errs)
	close(ids)
	for e := range errs {
		require.NoError(t, e)
	}
	var first string
	for id := range ids {
		if first == "" {
			first = id
		} else {
			require.Equal(t, first, id)
		}
	}
	forged := cmd
	forged.IdempotencyKey = structureDigest(uuid.NewString())
	forged.Basis.Resume.Source.DocumentID = uuid.NewString()
	_, e := f.compositions.Create(ctx, forged)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.NoError(t, f.db.Delete(&types.CareerDocument{}, "id=?", s.Resume.Basis.DocumentID).Error)
	_, e = f.compositions.Get(ctx, first, 0)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = f.compositions.Create(ctx, cmd)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerCompositionPostgresImmutableBaselineAndMigration(t *testing.T) {
	f := compositionPG(t, true)
	ctx := careerRepoContext(11, "alice")
	_, cmd := f.command(t, ctx)
	created, e := f.compositions.Create(ctx, cmd)
	require.NoError(t, e)
	require.Error(t, f.db.Model(&types.CareerCompositionSnapshot{}).Where("composition_id=?", created.ID).Update("stage", "succeeded").Error)
	require.Error(t, f.db.Exec(`INSERT INTO career_composition_snapshots(composition_id,revision,tenant_id,subject_id,stage,group_order,byte_size,created_at) SELECT composition_id,2,tenant_id,subject_id,'generated',group_order,byte_size,created_at FROM career_composition_snapshots WHERE composition_id=?`, created.ID).Error)
	require.Error(t, f.db.Exec(`INSERT INTO career_compositions(id,tenant_id,subject_id,resume_structure_id,resume_revision,job_structure_id,job_revision,basis,current_revision,created_at,updated_at) SELECT ?,tenant_id,subject_id,resume_structure_id,resume_revision,job_structure_id,job_revision,'{}'::jsonb,1,created_at,updated_at FROM career_compositions WHERE id=?`, uuid.NewString(), created.ID).Error)
	boundaryDown, e := os.ReadFile("../../../migrations/versioned/000141_career_composition_boundaries.down.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Exec(string(boundaryDown)).Error)
	down, e := os.ReadFile("../../../migrations/versioned/000140_career_compositions.down.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Exec(string(down)).Error)
	up, e := os.ReadFile("../../../migrations/versioned/000140_career_compositions.up.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Exec(string(up)).Error)
}
func TestCareerCompositionPostgresOwnerQuota(t *testing.T) {
	f := compositionPG(t)
	ctx := careerRepoContext(11, "alice")
	_, cmd := f.command(t, ctx)
	for i := 0; i < types.CareerCompositionMaxRecords; i++ {
		cmd.IdempotencyKey = structureDigest(uuid.NewString())
		_, e := f.compositions.Create(ctx, cmd)
		require.NoError(t, e)
	}
	_, e := f.compositions.Create(ctx, cmd)
	require.NoError(t, e)
	cmd.IdempotencyKey = structureDigest(uuid.NewString())
	_, e = f.compositions.Create(ctx, cmd)
	require.ErrorIs(t, e, types.ErrCareerCompositionLimit)
}

// Baseline storage is independent of proposal eligibility and model readiness.
func TestCareerCompositionPostgresUnconfirmedBaseline(t *testing.T) {
	f := compositionPG(t)
	ctx := careerRepoContext(11, "alice")
	sources, cmd := f.command(t, ctx)
	for _, source := range []*types.CareerStructure{sources.Resume, sources.Job} {
		claims := append([]types.CareerStructureClaim{}, source.Claims...)
		for i := range claims {
			claims[i].Status = "proposed"
		}
		_, err := f.structures.Review(ctx, source.ID, 1, claims, nil)
		require.NoError(t, err)
	}
	fresh, err := f.compositions.Sources(ctx, sources.Resume.ID, 2, sources.Job.ID, 2)
	require.NoError(t, err)
	cmd.Basis.Resume.Revision = 2
	cmd.Basis.Job.Revision = 2
	created, err := f.compositions.Create(ctx, cmd)
	require.NoError(t, err)
	require.Equal(t, created.BeforeOrder, created.AfterOrder)
	require.False(t, created.GenerationAvailable)
	require.False(t, created.ExportAvailable)
	var members []types.CareerStructureClaim
	for _, group := range created.Groups {
		require.False(t, group.Eligible)
		members = append(members, group.Members...)
	}
	require.Equal(t, fresh.Resume.Claims, members)
	_, err = f.compositions.Get(ctx, created.ID, 0)
	require.NoError(t, err)
}

func TestCareerCompositionBaselineLayout(t *testing.T) {
	a, b := uuid.NewString(), uuid.NewString()
	source := &types.CareerStructure{Basis: types.CareerStructureBasis{DocumentKind: types.CareerResume},
		Claims: []types.CareerStructureClaim{
			{ID: uuid.NewString(), GroupID: a, Kind: "experience", Value: "甲公司"},
			{ID: uuid.NewString(), GroupID: b, Kind: "experience", Value: "乙公司"},
			{ID: uuid.NewString(), GroupID: a, Kind: "experience", Value: "没有负责收入增长"},
		}}
	_, err := compositionBaselineGroups(source)
	require.ErrorIs(t, err, types.ErrCareerCompositionInvalid)
	source.Claims[2].GroupID = b
	groups, err := compositionBaselineGroups(source)
	require.NoError(t, err)
	require.Len(t, groups, 2)
	require.Equal(t, source.Claims[1:], groups[1].Members)
	require.False(t, groups[1].Eligible)
	source.Claims[2].Kind = "skill"
	_, err = compositionBaselineGroups(source)
	require.ErrorIs(t, err, types.ErrCareerCompositionInvalid)
}

func lockedCompositionBlocks(c *types.CareerComposition) []types.CareerCompositionBlock {
	blocks := []types.CareerCompositionBlock{}
	for _, g := range c.Groups {
		blocks = append(blocks, types.CareerCompositionBlock{ID: uuid.NewString(), GroupIDs: []string{g.ID}})
	}
	return blocks
}
func TestCareerCompositionPostgresBoundaryReviewHistoryCAS(t *testing.T) {
	f := compositionPG(t)
	ctx := careerRepoContext(11, "alice")
	_, cmd := f.command(t, ctx)
	base, err := f.compositions.Create(ctx, cmd)
	require.NoError(t, err)
	blocks := lockedCompositionBlocks(base)
	reviewed, err := f.compositions.Review(ctx, base.ID, 1, blocks)
	require.NoError(t, err)
	require.Equal(t, 2, reviewed.Revision)
	require.Equal(t, "boundary_reviewed", reviewed.Stage)
	require.Equal(t, blocks, reviewed.BoundaryReview.Blocks)
	require.Equal(t, base.Groups, reviewed.Groups)
	require.Equal(t, base.BeforeOrder, reviewed.AfterOrder)
	require.False(t, reviewed.GenerationAvailable)
	require.False(t, reviewed.ExportAvailable)
	historical, err := f.compositions.Get(ctx, base.ID, 1)
	require.NoError(t, err)
	require.Nil(t, historical.BoundaryReview)
	require.Equal(t, base, historical)
	_, err = f.compositions.Review(ctx, base.ID, 1, blocks)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	_, err = f.compositions.Review(careerRepoContext(11, "bob"), base.ID, 2, blocks)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	_, err = f.compositions.Review(careerRepoContext(12, "alice"), base.ID, 2, blocks)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	revs, total, err := f.compositions.Revisions(ctx, base.ID, 10, 0)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, revs, 2)
	for expected := 2; expected < 50; expected++ {
		_, err = f.compositions.Review(ctx, base.ID, expected, blocks)
		require.NoError(t, err)
	}
	_, err = f.compositions.Review(ctx, base.ID, 50, blocks)
	require.ErrorIs(t, err, types.ErrCareerCompositionLimit)
	require.NoError(t, f.compositions.Delete(ctx, base.ID, 50))
	var count int64
	require.NoError(t, f.db.Model(&types.CareerCompositionSnapshot{}).Where("composition_id=?", base.ID).Count(&count).Error)
	require.Zero(t, count)
}
func TestCareerCompositionPostgresBoundaryLockedProposedAndInvalid(t *testing.T) {
	f := compositionPG(t)
	ctx := careerRepoContext(11, "alice")
	sources, cmd := f.command(t, ctx)
	claims := append([]types.CareerStructureClaim{}, sources.Resume.Claims...)
	for i := range claims {
		claims[i].Status = "proposed"
	}
	_, err := f.structures.Review(ctx, sources.Resume.ID, 1, claims, nil)
	require.NoError(t, err)
	cmd.Basis.Resume.Revision = 2
	base, err := f.compositions.Create(ctx, cmd)
	require.NoError(t, err)
	blocks := lockedCompositionBlocks(base)
	_, err = f.compositions.Review(ctx, base.ID, 1, blocks)
	require.NoError(t, err)
	bad := append([]types.CareerCompositionBlock{}, blocks...)
	bad[0].Confirmed = true
	bad[0].Movable = true
	_, err = f.compositions.Review(ctx, base.ID, 2, bad)
	require.ErrorIs(t, err, types.ErrCareerCompositionInvalid)
	bad = append([]types.CareerCompositionBlock{}, blocks...)
	bad[0].GroupIDs = []string{uuid.NewString()}
	_, err = f.compositions.Review(ctx, base.ID, 2, bad)
	require.ErrorIs(t, err, types.ErrCareerCompositionInvalid)
	_, err = f.compositions.Review(ctx, base.ID, 2, nil)
	require.ErrorIs(t, err, types.ErrCareerCompositionInvalid)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE user_id='alice' AND tenant_id=11").Error)
	_, err = f.compositions.Review(ctx, base.ID, 2, blocks)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
}
func TestCareerCompositionPostgresBoundaryConcurrentAndSchema(t *testing.T) {
	f := compositionPG(t, true)
	ctx := careerRepoContext(11, "alice")
	_, cmd := f.command(t, ctx)
	base, err := f.compositions.Create(ctx, cmd)
	require.NoError(t, err)
	blocks := lockedCompositionBlocks(base)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := NewCareerCompositionRepository(f.db).Review(ctx, base.ID, 1, blocks)
			errs <- e
		}()
	}
	wg.Wait()
	close(errs)
	success, conflict := 0, 0
	for e := range errs {
		if e == nil {
			success++
		} else {
			require.ErrorIs(t, e, types.ErrCareerConflict)
			conflict++
		}
	}
	require.Equal(t, 1, success)
	require.Equal(t, 1, conflict)
	require.Error(t, f.db.Exec("UPDATE career_composition_snapshots SET boundary_review='{}'::jsonb WHERE composition_id=? AND revision=2", base.ID).Error)
	require.Error(t, f.db.Exec("INSERT INTO career_composition_snapshots(composition_id,revision,tenant_id,subject_id,stage,group_order,byte_size,created_at,boundary_review) SELECT composition_id,3,tenant_id,subject_id,'boundary_reviewed',group_order,byte_size,created_at,'{}'::jsonb FROM career_composition_snapshots WHERE composition_id=? AND revision=2", base.ID).Error)
	down, err := os.ReadFile("../../../migrations/versioned/000141_career_composition_boundaries.down.sql")
	require.NoError(t, err)
	require.Error(t, f.db.Exec(string(down)).Error) // never drop reviewed history
	require.NoError(t, f.compositions.Delete(ctx, base.ID, 2))
	require.NoError(t, f.db.Exec(string(down)).Error)
	up, err := os.ReadFile("../../../migrations/versioned/000141_career_composition_boundaries.up.sql")
	require.NoError(t, err)
	require.NoError(t, f.db.Exec(string(up)).Error)
}

func TestCareerCompositionPostgresExplicitMovableReviewAndSourceCascade(t *testing.T) {
	f := compositionPG(t)
	ctx := careerRepoContext(11, "alice")
	sources, cmd := f.command(t, ctx)
	base, err := f.compositions.Create(ctx, cmd)
	require.NoError(t, err)
	blocks := lockedCompositionBlocks(base)
	for i := range blocks {
		blocks[i].Confirmed = true
		blocks[i].Movable = true
	}
	reviewed, err := f.compositions.Review(ctx, base.ID, 1, blocks)
	require.NoError(t, err)
	require.Equal(t, blocks, reviewed.BoundaryReview.Blocks)
	require.Equal(t, sources.Resume.Basis, reviewed.BoundaryReview.ResumeBasis)
	require.Equal(t, sources.Job.Basis, reviewed.BoundaryReview.JobBasis)
	require.False(t, reviewed.GenerationAvailable)
	require.False(t, reviewed.ExportAvailable)
	require.Equal(t, base.BeforeOrder, reviewed.AfterOrder)
	replay, err := f.compositions.Create(ctx, cmd)
	require.NoError(t, err)
	require.Equal(t, reviewed, replay)
	// The immutable historical baseline does not gain later confirmation.
	historical, err := f.compositions.Get(ctx, base.ID, 1)
	require.NoError(t, err)
	require.Nil(t, historical.BoundaryReview)
	require.NoError(t, f.db.Delete(&types.CareerDocument{}, "id=?", sources.Resume.Basis.DocumentID).Error)
	_, err = f.compositions.Get(ctx, base.ID, 2)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	_, err = f.compositions.Review(ctx, base.ID, 2, blocks)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	_, err = f.compositions.Create(ctx, cmd)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerCompositionSnapshot{}).Where("composition_id=?", base.ID).Count(&count).Error)
	require.Zero(t, count)
}
