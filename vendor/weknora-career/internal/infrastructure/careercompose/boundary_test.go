package careercompose

import (
	cs "github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestExplicitBoundaryRequiredAndBoundToExactPins(t *testing.T) {
	r, j := fixture()
	_, err := Prepare(r, j)
	require.ErrorIs(t, err, ErrNoEligible)
	good := fixtureReview(r, j)
	for _, change := range []func(*BoundaryReview){
		func(b *BoundaryReview) { b.ResumeID = uuid.NewString() }, func(b *BoundaryReview) { b.ResumeRevision++ },
		func(b *BoundaryReview) { b.JobID = uuid.NewString() }, func(b *BoundaryReview) { b.JobRevision++ },
		func(b *BoundaryReview) { b.ResumeBasis.TextSHA256 = "changed" }, func(b *BoundaryReview) { b.JobBasis.SourceSHA256 = "changed" },
		func(b *BoundaryReview) { b.Blocks = b.Blocks[:2] },
		func(b *BoundaryReview) { b.Blocks[0].GroupIDs = append(b.Blocks[0].GroupIDs, b.Blocks[1].GroupIDs[0]) },
		func(b *BoundaryReview) { b.Blocks[0], b.Blocks[1] = b.Blocks[1], b.Blocks[0] },
		func(b *BoundaryReview) { b.Blocks[0].GroupIDs[0] = uuid.NewString() },
		func(b *BoundaryReview) { b.Blocks[0].Confirmed = false },
		func(b *BoundaryReview) { b.Blocks[0].ID = b.Blocks[1].ID },
	} {
		b := clone(good)
		change(&b)
		_, err = PrepareWithBlocks(r, j, b)
		require.Error(t, err)
	}
	r.Claims[0].Status = "proposed"
	_, err = PrepareWithBlocks(r, j, good)
	require.ErrorIs(t, err, ErrNoEligible)
	good.Blocks[0].Movable = false
	p, err := PrepareWithBlocks(r, j, good)
	require.NoError(t, err)
	require.Len(t, p.ModelInput().Groups, 2)
}
func TestExplicitLockedIdentityNotSentAndNoImplicitExport(t *testing.T) {
	r, j := fixture()
	r.Claims[0].Kind = "identity"
	r.Claims[0].Field = "contact"
	r.Claims[0].Value = "PRIVATE_CONTACT"
	b := fixtureReview(r, j)
	_, err := PrepareWithBlocks(r, j, b)
	require.ErrorIs(t, err, ErrInvalid)
	b.Blocks[0].Movable = false
	b.Blocks[0].Confirmed = false
	r.Claims[0].Status = "proposed"
	p, err := PrepareWithBlocks(r, j, b)
	require.NoError(t, err)
	require.Len(t, p.ModelInput().Groups, 2)
	ids := []string{b.Blocks[2].ID, b.Blocks[1].ID}
	proposal, err := p.Parse(output(ids))
	require.NoError(t, err)
	view, err := proposal.Preview([]Decision{{ids[0], "accepted"}, {ids[1], "accepted"}})
	require.NoError(t, err)
	require.Equal(t, "PRIVATE_CONTACT", view.Groups[0].Members[0].Value)
	require.False(t, view.CanConfirm)
}
func TestGeneratedEmployerBulletsRequireExplicitWholeBlocks(t *testing.T) {
	text := "工作经历\n甲公司 实习生 2023\n- 协助转化率提升10%，未独立负责\n\n乙公司 实习生 2024\n- 维护数据报表"
	run, parser := uuid.NewString(), "career-private-docreader/v2"
	basis := types.CareerStructureBasis{DocumentID: uuid.NewString(), VersionID: uuid.NewString(), DocumentKind: "resume", SourceSHA256: strings.Repeat("a", 64), TextSHA256: cs.SHA256(text), SourceProvenance: "extracted_resume", ExtractionRunID: &run, ParserVersion: &parser, SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}
	generated, err := cs.Generate(basis, text, nil)
	require.NoError(t, err)
	require.Len(t, generated.Claims, 4)
	for i := range generated.Claims {
		generated.Claims[i].Status = "confirmed"
	}
	_, j := fixture()
	r := &types.CareerStructure{ID: uuid.NewString(), Revision: 1, Basis: basis, Claims: generated.Claims}
	_, err = Prepare(r, j)
	require.ErrorIs(t, err, ErrNoEligible)
	b := fixtureReview(r, j)
	b.Blocks = []ConfirmedBlock{
		{ID: uuid.NewString(), GroupIDs: []string{r.Claims[0].GroupID, r.Claims[1].GroupID}, Confirmed: true, Movable: true},
		{ID: uuid.NewString(), GroupIDs: []string{r.Claims[2].GroupID, r.Claims[3].GroupID}, Confirmed: true, Movable: true},
	}
	p, err := PrepareWithBlocks(r, j, b)
	require.NoError(t, err)
	_, err = p.Parse(output([]string{r.Claims[0].GroupID, r.Claims[2].GroupID, r.Claims[1].GroupID, r.Claims[3].GroupID}))
	require.Error(t, err)
	proposal, err := p.Parse(output([]string{b.Blocks[1].ID, b.Blocks[0].ID}))
	require.NoError(t, err)
	view, err := proposal.Preview([]Decision{{b.Blocks[0].ID, "accepted"}, {b.Blocks[1].ID, "accepted"}})
	require.NoError(t, err)
	require.Equal(t, r.Claims[2:4], view.Groups[0].Members)
	require.Equal(t, r.Claims[:2], view.Groups[1].Members)
	require.True(t, view.CanConfirm)
}
func TestExplicitBlockCanRetainUnclassifiedTitleAndManualProvenance(t *testing.T) {
	r, j := fixture()
	r.Claims[0].Kind = "unclassified"
	r.Claims[0].Origin = "manual"
	r.Claims[0].Value = "甲公司标题"
	b := fixtureReview(r, j)
	b.Blocks = []ConfirmedBlock{{ID: uuid.NewString(), GroupIDs: []string{r.Claims[0].GroupID, r.Claims[1].GroupID, r.Claims[2].GroupID}, Confirmed: true, Movable: true}}
	p, err := PrepareWithBlocks(r, j, b)
	require.NoError(t, err)
	require.Equal(t, "reviewed_block", p.Groups()[0].Kind)
	require.Equal(t, r.Claims, p.Groups()[0].Members)
	require.Equal(t, "manual", p.ModelInput().Groups[0].Members[0].Origin)
	b.Blocks[0].GroupIDs[0] = "changed"
	require.Equal(t, r.Claims, p.Groups()[0].Members)
}

func TestSaveLockedBoundaryDoesNotAuthorizeGeneration(t *testing.T) {
	r, j := fixture()
	b := fixtureReview(r, j)
	for i := range b.Blocks {
		b.Blocks[i].Movable = false
		b.Blocks[i].Confirmed = false
	}
	for i := range r.Claims {
		r.Claims[i].Status = "proposed"
	}
	for i := range j.Claims {
		j.Claims[i].Status = "proposed"
	}
	require.NoError(t, ValidateBoundary(r, j, b))
	_, err := PrepareWithBlocks(r, j, b)
	require.ErrorIs(t, err, ErrNoEligible)
	b.Blocks[0].Movable = true
	require.Error(t, ValidateBoundary(r, j, b))
	b.Blocks[0].Movable = false
	b.Blocks = b.Blocks[:len(b.Blocks)-1]
	require.Error(t, ValidateBoundary(r, j, b))
}

func TestReviewedBoundarySharedEntryKeepsOrderingLocked(t *testing.T) {
	resume, job := fixture()
	review := fixtureReview(resume, job)
	for i := range review.Blocks {
		review.Blocks[i].Movable = false
	}
	p, e := PrepareReviewedBlocks(resume, job, review)
	require.NoError(t, e)
	require.Len(t, p.Groups(), len(review.Blocks))
	require.Empty(t, p.ModelInput().Groups)
	_, e = PrepareWithBlocks(resume, job, review)
	require.ErrorIs(t, e, ErrNoEligible)
}
