package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/application/careermatchreview"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
)

type matchRepoDouble struct {
	src                              *types.CareerMatchSources
	current                          *types.CareerMatchReport
	err                              error
	creates, reviews, deletes, reads int
	key                              string
}

func (r *matchRepoDouble) Sources(context.Context, string, int, string, int) (*types.CareerMatchSources, error) {
	r.reads++
	return r.src, r.err
}
func (r *matchRepoDouble) Create(_ context.Context, v types.CareerMatchCreate) (*types.CareerMatchReport, error) {
	r.creates++
	r.key = v.IdempotencyKey
	r.current = &types.CareerMatchReport{ID: uuid.NewString(), Basis: v.Basis, Revision: 1, CareerMatchContent: v.Content}
	return r.current, r.err
}
func (r *matchRepoDouble) Get(context.Context, string, int) (*types.CareerMatchReport, error) {
	r.reads++
	return r.current, r.err
}
func (r *matchRepoDouble) List(context.Context, int, int) ([]*types.CareerMatchSummary, int64, error) {
	r.reads++
	return []*types.CareerMatchSummary{}, 0, r.err
}
func (r *matchRepoDouble) Review(_ context.Context, _ string, _ int, v types.CareerMatchContent) (*types.CareerMatchReport, error) {
	r.reviews++
	if r.err != nil {
		return nil, r.err
	}
	copy := *r.current
	copy.Revision++
	copy.CareerMatchContent = v
	r.current = &copy
	return &copy, nil
}
func (r *matchRepoDouble) Revisions(context.Context, string, int, int) ([]*types.CareerMatchRevisionSummary, int64, error) {
	r.reads++
	return []*types.CareerMatchRevisionSummary{}, 0, r.err
}
func (r *matchRepoDouble) Delete(context.Context, string, int) error { r.deletes++; return r.err }
func matchFixture() (*matchRepoDouble, context.Context, types.CareerMatchCreateWrite) {
	mk := func(kind string) *types.CareerStructure {
		return &types.CareerStructure{ID: uuid.NewString(), Revision: 2, Basis: types.CareerStructureBasis{DocumentID: uuid.NewString(), VersionID: uuid.NewString(), DocumentKind: kind, SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion, SourceSHA256: "source", TextSHA256: "text"}}
	}
	resume, job := mk(types.CareerResume), mk(types.CareerJob)
	resume.Claims = []types.CareerStructureClaim{{ID: uuid.NewString(), Kind: "skill", Status: "confirmed"}, {ID: uuid.NewString(), Kind: "project", Status: "proposed"}}
	job.Claims = []types.CareerStructureClaim{{ID: uuid.NewString(), Kind: "jd_requirement", Status: "confirmed"}, {ID: uuid.NewString(), Kind: "jd_requirement", Status: "proposed"}}
	r := &matchRepoDouble{src: &types.CareerMatchSources{Resume: resume, Job: job, ResumeCurrentRevision: 2, JobCurrentRevision: 2}}
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	in := types.CareerMatchCreateWrite{ResumeStructureID: resume.ID, ResumeRevision: 2, JobStructureID: job.ID, JobRevision: 2, IdempotencyKey: uuid.NewString()}
	return r, ctx, in
}
func TestCareerMatchServicePinnedReviewAndCAS(t *testing.T) {
	r, ctx, in := matchFixture()
	s := NewCareerMatchService(r)
	v, err := s.Create(ctx, in)
	require.NoError(t, err)
	require.Nil(t, v.Totals.ScoreBasisPoints)
	require.Len(t, r.key, 64)
	require.NotEqual(t, in.IdempotencyKey, r.key)
	require.Equal(t, 1, v.Selection.PendingCount)
	a := careermatchreview.Inputs(v.CareerMatchContent)
	a[0].Status = "supported"
	a[0].EvidenceClaimIDs = []string{r.src.Resume.Claims[0].ID}
	a[0].Reason = "人工依据确认"
	a[0].Weight = 3
	v, err = s.Review(ctx, v.ID, types.CareerMatchReviewWrite{ExpectedRevision: 1, Assessments: a})
	require.NoError(t, err)
	require.Equal(t, 10000, *v.Totals.ScoreBasisPoints)
	_, err = s.Review(ctx, v.ID, types.CareerMatchReviewWrite{ExpectedRevision: 1, Assessments: a})
	require.ErrorIs(t, err, types.ErrCareerConflict)
	require.Equal(t, 1, r.reviews)
	r.src.ResumeCurrentRevision = 3 // current revision drift does not silently re-pin evidence
	_, err = s.Review(ctx, v.ID, types.CareerMatchReviewWrite{ExpectedRevision: 2, Assessments: a})
	require.NoError(t, err)
	r.src.Resume.Basis.TextSHA256 = "mutated"
	_, err = s.Review(ctx, v.ID, types.CareerMatchReviewWrite{ExpectedRevision: 3, Assessments: a})
	require.ErrorIs(t, err, types.ErrCareerConflict)
}
func TestCareerMatchServiceRejectsUnconfirmedAndForgedEvidence(t *testing.T) {
	for _, mode := range []string{"unconfirmed", "forged", "missing", "duplicate", "gap-support", "unknown-support", "no-reason"} {
		t.Run(mode, func(t *testing.T) {
			r, ctx, in := matchFixture()
			s := NewCareerMatchService(r)
			v, err := s.Create(ctx, in)
			require.NoError(t, err)
			a := careermatchreview.Inputs(v.CareerMatchContent)
			a[0].Status = "supported"
			a[0].Reason = "确认"
			a[0].EvidenceClaimIDs = []string{r.src.Resume.Claims[0].ID}
			switch mode {
			case "unconfirmed":
				a[0].EvidenceClaimIDs = []string{r.src.Resume.Claims[1].ID}
			case "forged":
				a[0].EvidenceClaimIDs = []string{uuid.NewString()}
			case "missing":
				a = []types.CareerMatchAssessmentInput{}
			case "duplicate":
				a = append(a, a[0])
			case "gap-support":
				a[0].Status = "gap"
			case "unknown-support":
				a[0].Status = "unknown"
			case "no-reason":
				a[0].Reason = " "
			}
			_, err = s.Review(ctx, v.ID, types.CareerMatchReviewWrite{ExpectedRevision: 1, Assessments: a})
			require.Error(t, err)
			require.Zero(t, r.reviews)
		})
	}
}
func TestCareerMatchServiceScopeLimitsAndRevocation(t *testing.T) {
	r, ctx, in := matchFixture()
	s := NewCareerMatchService(r)
	_, err := s.Create(context.Background(), in)
	require.Error(t, err)
	require.Zero(t, r.reads)
	in.ResumeRevision = 0
	_, err = s.Create(ctx, in)
	require.ErrorIs(t, err, types.ErrCareerMatchInvalid)
	require.Zero(t, r.reads)
	_, _, err = s.List(ctx, 101, 0)
	require.ErrorIs(t, err, types.ErrCareerMatchInvalid)
	require.Zero(t, r.reads)
	require.ErrorIs(t, s.Delete(ctx, uuid.NewString(), 0), types.ErrCareerMatchInvalid)
	require.Zero(t, r.deletes)
	in.ResumeRevision = 2
	r.err = types.ErrCareerForbidden
	_, err = s.Create(ctx, in)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	require.Zero(t, r.creates)
}
