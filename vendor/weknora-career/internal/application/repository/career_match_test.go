package repository

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/careermatchreview"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type matchFixture struct {
	*structureFixture
	matches interfaces.CareerMatchRepository
}

func matchPG(t *testing.T, legacy ...bool) *matchFixture {
	t.Helper()
	f := structurePG(t, legacy...)
	if careerLegacyFixture(legacy) {
		up, e := os.ReadFile("../../../migrations/versioned/000139_career_matches.up.sql")
		require.NoError(t, e)
		require.NoError(t, f.db.Exec(string(up)).Error)
	}
	return &matchFixture{f, NewCareerMatchRepository(f.db)}
}
func (f *matchFixture) pair(t *testing.T, ctx context.Context) (*types.CareerMatchSources, types.CareerMatchCreate) {
	t.Helper()
	resume, e := f.source.Write(ctx, careerSourceCommand(types.CareerResume))
	require.NoError(t, e)
	rb := f.basis(t, ctx, resume)
	rc := structureCommand(rb)
	rc.Claims[0].Status = "confirmed"
	rc.Claims[0].Kind = "skill"
	rs, e := f.structures.Create(ctx, rc)
	require.NoError(t, e)
	job := f.job(t, ctx, "需要 Go 开发经验")
	jb := f.basis(t, ctx, job)
	jc := structureCommand(jb)
	jc.Claims[0].Status = "confirmed"
	jc.Claims[0].Kind = "jd_requirement"
	js, e := f.structures.Create(ctx, jc)
	require.NoError(t, e)
	sources, e := f.matches.Sources(ctx, rs.ID, rs.Revision, js.ID, js.Revision)
	require.NoError(t, e)
	pins, e := careermatchreview.Pins(sources)
	require.NoError(t, e)
	content, e := careermatchreview.Build(sources, nil, true)
	require.NoError(t, e)
	return sources, types.CareerMatchCreate{Basis: pins, Content: content, IdempotencyKey: structureDigest(uuid.NewString())}
}
func matchSupported(t *testing.T, s *types.CareerMatchSources) types.CareerMatchContent {
	t.Helper()
	content, e := careermatchreview.Build(s, []types.CareerMatchAssessmentInput{{RequirementID: s.Job.Claims[0].ID, Weight: 3, Status: "supported", EvidenceClaimIDs: []string{s.Resume.Claims[0].ID}, Reason: "个人确认此材料可支撑要求"}}, false)
	require.NoError(t, e)
	return content
}
func TestCareerMatchPostgresLifecycleCASHistoryAndDelete(t *testing.T) {
	f := matchPG(t)
	ctx := careerRepoContext(11, "alice")
	s, cmd := f.pair(t, ctx)
	created, e := f.matches.Create(ctx, cmd)
	require.NoError(t, e)
	require.Nil(t, created.Totals.ScoreBasisPoints)
	content := matchSupported(t, s)
	updated, e := f.matches.Review(ctx, created.ID, 1, content)
	require.NoError(t, e)
	require.Equal(t, 2, updated.Revision)
	require.Equal(t, 10000, *updated.Totals.ScoreBasisPoints)
	_, e = f.matches.Review(ctx, created.ID, 1, content)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	replay, e := f.matches.Create(ctx, cmd)
	require.NoError(t, e)
	require.Equal(t, updated, replay)
	old, e := f.matches.Get(ctx, created.ID, 1)
	require.NoError(t, e)
	require.Nil(t, old.Totals.ScoreBasisPoints)
	rows, total, e := f.matches.List(ctx, 20, 0)
	require.NoError(t, e)
	require.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	revs, total, e := f.matches.Revisions(ctx, created.ID, 20, 0)
	require.NoError(t, e)
	require.EqualValues(t, 2, total)
	require.Len(t, revs, 2)
	require.ErrorIs(t, f.matches.Delete(ctx, created.ID, 1), types.ErrCareerConflict)
	require.NoError(t, f.matches.Delete(ctx, created.ID, 2))
	_, e = f.matches.Create(ctx, cmd)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	var receipt types.CareerMatchReceipt
	require.NoError(t, f.db.Take(&receipt, "request_key=?", cmd.IdempotencyKey).Error)
	require.Nil(t, receipt.ReportID)
	require.Empty(t, receipt.Fingerprint)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerMatchSnapshot{}).Count(&count).Error)
	require.Zero(t, count)
}
func TestCareerMatchPostgresPinsIsolationAndRevocation(t *testing.T) {
	f := matchPG(t)
	ctx := careerRepoContext(11, "alice")
	s, cmd := f.pair(t, ctx)
	report, e := f.matches.Create(ctx, cmd)
	require.NoError(t, e)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = f.matches.Get(other, report.ID, 0)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = f.matches.Sources(other, s.Resume.ID, 1, s.Job.ID, 1)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		require.ErrorIs(t, f.matches.Delete(other, report.ID, 1), types.ErrCareerNotFound)
	}
	claims := append([]types.CareerStructureClaim{}, s.Resume.Claims...)
	claims[0].Status = "rejected"
	_, e = f.structures.Review(ctx, s.Resume.ID, 1, claims, nil)
	require.NoError(t, e)
	pinned, e := f.matches.Get(ctx, report.ID, 0)
	require.NoError(t, e)
	require.True(t, pinned.ReviewState.ResumeChanged)
	require.Equal(t, 1, pinned.Basis.Resume.Revision)
	// A later rejection does not rewrite historical confirmation; evidence remains
	// explicitly pinned and the current-review notice exposes the difference.
	_, e = f.matches.Review(ctx, report.ID, 1, matchSupported(t, s))
	require.NoError(t, e)
	forged := cmd
	forged.IdempotencyKey = structureDigest(uuid.NewString())
	forged.Basis.Resume.Source.DocumentID = uuid.NewString()
	_, e = f.matches.Create(ctx, forged)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE user_id='alice' AND tenant_id=11").Error)
	_, e = f.matches.Get(ctx, report.ID, 0)
	require.Error(t, e)
}
func TestCareerMatchPostgresConcurrentCASAndSourceCascade(t *testing.T) {
	f := matchPG(t)
	ctx := careerRepoContext(11, "alice")
	s, cmd := f.pair(t, ctx)
	report, e := f.matches.Create(ctx, cmd)
	require.NoError(t, e)
	parallel := NewCareerMatchRepository(structureParallel(t, f.structureFixture))
	content := matchSupported(t, s)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, e := parallel.Review(ctx, report.ID, 1, content); errs <- e }()
	}
	wg.Wait()
	close(errs)
	ok, conflicts := 0, 0
	for e := range errs {
		if e == nil {
			ok++
		} else if errors.Is(e, types.ErrCareerConflict) {
			conflicts++
		} else {
			t.Fatal(e)
		}
	}
	require.Equal(t, 1, ok)
	require.Equal(t, 1, conflicts)
	// Underlying source deletion removes structure, report and histories, while
	// retaining only opaque idempotency tombstones.
	require.NoError(t, f.db.Delete(&types.CareerDocument{}, "id=?", s.Resume.Basis.DocumentID).Error)
	_, e = f.matches.Get(ctx, report.ID, 0)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = f.matches.Create(ctx, cmd)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerMatchPostgresRejectsForgedContentAndMigrationRoundTrip(t *testing.T) {
	f := matchPG(t, true)
	ctx := careerRepoContext(11, "alice")
	s, cmd := f.pair(t, ctx)
	bad := cmd
	bad.Content.Totals.LowerBasisPoints = 9000
	_, e := f.matches.Create(ctx, bad)
	require.ErrorIs(t, e, types.ErrCareerMatchInvalid)
	report, e := f.matches.Create(ctx, cmd)
	require.NoError(t, e)
	content := matchSupported(t, s)
	content.Totals.EarnedHalfUnits++
	_, e = f.matches.Review(ctx, report.ID, 1, content)
	require.ErrorIs(t, e, types.ErrCareerMatchInvalid)
	require.Error(t, f.db.Model(&types.CareerMatchSnapshot{}).Where("report_id=?", report.ID).Update("byte_size", 1).Error)
	require.Error(t, f.db.Exec(`INSERT INTO career_match_reports
 (id,tenant_id,subject_id,resume_structure_id,resume_revision,job_structure_id,job_revision,basis,current_revision,created_at,updated_at)
 SELECT ?,tenant_id,subject_id,resume_structure_id,resume_revision,job_structure_id,job_revision,'{}'::jsonb,1,created_at,updated_at
 FROM career_match_reports WHERE id=?`, uuid.NewString(), report.ID).Error)
	require.Error(t, f.db.Exec(`INSERT INTO career_match_snapshots(report_id,revision,tenant_id,subject_id,content,byte_size,created_at)
 SELECT report_id,2,tenant_id,subject_id,'{}'::jsonb,2,created_at FROM career_match_snapshots WHERE report_id=?`, report.ID).Error)

	down, e := os.ReadFile("../../../migrations/versioned/000139_career_matches.down.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Exec(string(down)).Error)
	up, e := os.ReadFile("../../../migrations/versioned/000139_career_matches.up.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Exec(string(up)).Error)
}

func TestCareerMatchPostgresConcurrentReplayLimitsAndRevokedList(t *testing.T) {
	f := matchPG(t)
	ctx := careerRepoContext(11, "alice")
	_, cmd := f.pair(t, ctx)
	parallel := NewCareerMatchRepository(structureParallel(t, f.structureFixture))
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
	// The per-owner ceiling includes reports even if they pin the same source.
	for i := 1; i < types.CareerMatchMaxReports; i++ {
		next := cmd
		next.IdempotencyKey = structureDigest(uuid.NewString())
		_, e := f.matches.Create(ctx, next)
		require.NoError(t, e)
	}
	next := cmd
	next.IdempotencyKey = structureDigest(uuid.NewString())
	_, e := f.matches.Create(ctx, next)
	require.ErrorIs(t, e, types.ErrCareerMatchLimit)
	_, e = f.matches.Create(ctx, cmd)
	require.NoError(t, e) // replay works at quota
	_, _, e = f.matches.List(ctx, 0, 0)
	require.ErrorIs(t, e, types.ErrCareerMatchInvalid)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE user_id='alice' AND tenant_id=11").Error)
	_, _, e = f.matches.List(ctx, 20, 0)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
}
