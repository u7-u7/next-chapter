package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type structureRepoDouble struct {
	source                   *types.CareerStructureSource
	current                  *types.CareerStructure
	err                      error
	createCalls, reviewCalls int
	receivedKey              string
	basisCalls               int
	receivedRun              *string
	getCalls                 int
	onBasis                  func(int) error
	onGet                    func(int) error
}

func (r *structureRepoDouble) Basis(_ context.Context, _, _, _ string, run *string) (*types.CareerStructureSource, error) {
	r.basisCalls++
	if r.onBasis != nil {
		if e := r.onBasis(r.basisCalls); e != nil {
			return nil, e
		}
	}
	r.receivedRun = run
	if r.err != nil {
		return nil, r.err
	}
	// Faithfully model the real source resolver: a manual JD cannot acquire an
	// extraction merely because the HTTP input now permits file-JD references.
	if r.source != nil {
		expected := r.source.Basis.ExtractionRunID
		if (expected == nil) != (run == nil) || (expected != nil && run != nil && *expected != *run) {
			return nil, types.ErrCareerStructureInvalid
		}
	}
	return r.source, r.err
}
func (r *structureRepoDouble) Create(_ context.Context, v types.CareerStructureCreate) (*types.CareerStructure, error) {
	r.createCalls++
	r.receivedKey = v.IdempotencyKey
	if r.err != nil {
		return nil, r.err
	}
	r.current = &types.CareerStructure{ID: uuid.NewString(), Basis: v.Basis, Revision: 1, Claims: v.Claims, Diagnostics: v.Diagnostics}
	return r.current, nil
}
func (r *structureRepoDouble) Get(context.Context, string, int) (*types.CareerStructure, error) {
	r.getCalls++
	if r.onGet != nil {
		if e := r.onGet(r.getCalls); e != nil {
			return nil, e
		}
	}
	return r.current, r.err
}
func (r *structureRepoDouble) List(context.Context, string, string, string, int, int) ([]*types.CareerStructureSummary, int64, error) {
	return []*types.CareerStructureSummary{}, 0, r.err
}
func (r *structureRepoDouble) Review(_ context.Context, _ string, _ int, c []types.CareerStructureClaim, d []types.CareerStructureDiagnostic) (*types.CareerStructure, error) {
	r.reviewCalls++
	if r.err != nil {
		return nil, r.err
	}
	copy := *r.current
	copy.Revision++
	copy.Claims = c
	copy.Diagnostics = d
	r.current = &copy
	return &copy, nil
}
func (r *structureRepoDouble) Revisions(context.Context, string, int, int) ([]*types.CareerStructureRevisionSummary, int64, error) {
	return []*types.CareerStructureRevisionSummary{}, 0, r.err
}
func structureFixture() (*structureRepoDouble, context.Context) {
	text := "岗位要求\n- Java or Python\n- 不要求商业工作经验"
	digest := sha256.Sum256([]byte(text))
	hash := hex.EncodeToString(digest[:])
	repo := &structureRepoDouble{source: &types.CareerStructureSource{Basis: types.CareerStructureBasis{DocumentID: uuid.NewString(), VersionID: uuid.NewString(), DocumentKind: types.CareerJob, SourceSHA256: hash, TextSHA256: hash, SourceProvenance: "provided_job_text", SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}, Text: text, Blocks: []types.SourceBlock{}}}
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	return repo, ctx
}
func structureInputs(claims []types.CareerStructureClaim) []types.CareerStructureClaimInput {
	result := make([]types.CareerStructureClaimInput, 0, len(claims))
	for _, c := range claims {
		v := types.CareerStructureClaimInput{ID: c.ID, GroupID: c.GroupID, Kind: c.Kind, Field: c.Field, Value: c.Value, Status: c.Status, Evidence: []types.CareerStructureEvidenceInput{}}
		for _, e := range c.Evidence {
			v.Evidence = append(v.Evidence, types.CareerStructureEvidenceInput{Start: e.Start, End: e.End})
		}
		result = append(result, v)
	}
	return result
}

func TestCareerResumeDiagnosisReadOnlyScopeAndDeletionFence(t *testing.T) {
	for _, withReview := range []bool{false, true} {
		t.Run(fmt.Sprint(withReview), func(t *testing.T) {
			repo, ctx := structureFixture()
			run, parser := uuid.NewString(), "career-private-docreader/v2"
			repo.source.Basis.DocumentKind = types.CareerResume
			repo.source.Basis.SourceProvenance = "extracted_resume"
			repo.source.Basis.ExtractionRunID = &run
			repo.source.Basis.ParserVersion = &parser
			svc := NewCareerStructureService(repo)
			input := types.CareerResumeDiagnosisWrite{ExtractionRunID: run}
			if withReview {
				repo.current = &types.CareerStructure{ID: uuid.NewString(), Revision: 1, Basis: repo.source.Basis, Claims: []types.CareerStructureClaim{}}
				input.Review = &types.CareerResumeDiagnosisReviewPin{StructureID: repo.current.ID, Revision: 1}
			}
			report, e := svc.Diagnose(ctx, repo.source.Basis.DocumentID, repo.source.Basis.VersionID, input)
			require.NoError(t, e)
			require.NotNil(t, report)
			require.Zero(t, repo.createCalls)
			require.Zero(t, repo.reviewCalls)
			repo.basisCalls = 0
			repo.getCalls = 0
			if withReview {
				repo.onGet = func(n int) error {
					if n == 2 {
						return types.ErrCareerNotFound
					}
					return nil
				}
			} else {
				repo.onBasis = func(n int) error {
					if n == 2 {
						return types.ErrCareerNotFound
					}
					return nil
				}
			}
			report, e = svc.Diagnose(ctx, repo.source.Basis.DocumentID, repo.source.Basis.VersionID, input)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			require.Nil(t, report)
			_, e = svc.Diagnose(context.Background(), repo.source.Basis.DocumentID, repo.source.Basis.VersionID, input)
			require.ErrorIs(t, e, types.ErrCareerUnauthorized)
		})
	}
}
func TestCareerStructureServiceEvidenceReviewAndCAS(t *testing.T) {
	repo, ctx := structureFixture()
	svc := NewCareerStructureService(repo)
	basis := repo.source.Basis
	key := uuid.NewString()
	value, err := svc.Generate(ctx, types.CareerJob, basis.DocumentID, basis.VersionID, types.CareerStructureCreateWrite{IdempotencyKey: key})
	require.NoError(t, err)
	require.NotEmpty(t, value.Claims)
	require.Len(t, repo.receivedKey, 64)
	require.NotEqual(t, key, repo.receivedKey)
	for _, claim := range value.Claims {
		require.Equal(t, "proposed", claim.Status)
		require.Equal(t, "source_literal", claim.Origin)
	}
	input := structureInputs(value.Claims)
	input[0].Status = "confirmed"
	reviewed, err := svc.Review(ctx, value.ID, types.CareerStructureReviewWrite{ExpectedRevision: 1, Claims: input})
	require.NoError(t, err)
	require.Equal(t, 2, reviewed.Revision)
	require.Equal(t, "confirmed", reviewed.Claims[0].Status)
	_, err = svc.Review(ctx, value.ID, types.CareerStructureReviewWrite{ExpectedRevision: 1, Claims: input})
	require.ErrorIs(t, err, types.ErrCareerConflict)
	require.Equal(t, 1, repo.reviewCalls)
	input = structureInputs(reviewed.Claims)
	input[0].Value = "用户补充的非原文描述"
	input[0].Status = "proposed"
	edited, err := svc.Review(ctx, value.ID, types.CareerStructureReviewWrite{ExpectedRevision: 2, Claims: input})
	require.NoError(t, err)
	require.Equal(t, "manual", edited.Claims[0].Origin)
	require.Equal(t, "context", edited.Claims[0].EvidenceUse)
	require.Nil(t, edited.Claims[0].RuleID)
	old := repo.source.Basis
	repo.source.Basis.TextSHA256 = "changed"
	_, err = svc.Review(ctx, value.ID, types.CareerStructureReviewWrite{ExpectedRevision: 3, Claims: input})
	require.ErrorIs(t, err, types.ErrCareerConflict)
	repo.source.Basis = old
	historical := *repo.current
	historical.Basis.RulesetVersion = "older-ruleset-v0"
	repo.current = &historical
	_, err = svc.Review(ctx, value.ID, types.CareerStructureReviewWrite{ExpectedRevision: 3, Claims: input})
	require.ErrorIs(t, err, types.ErrCareerConflict) // never reinterpret pinned history with current rules
	repo.current.Basis = old
	_, err = svc.Review(ctx, value.ID, types.CareerStructureReviewWrite{ExpectedRevision: 3, Claims: nil})
	require.ErrorIs(t, err, types.ErrCareerStructureInvalid)
}
func TestCareerStructureServiceAdmissionAndValidation(t *testing.T) {
	repo, ctx := structureFixture()
	svc := NewCareerStructureService(repo)
	b := repo.source.Basis
	_, err := svc.Generate(context.Background(), types.CareerJob, b.DocumentID, b.VersionID, types.CareerStructureCreateWrite{IdempotencyKey: uuid.NewString()})
	require.ErrorIs(t, err, types.ErrCareerUnauthorized)
	_, err = svc.Generate(ctx, types.CareerResume, b.DocumentID, b.VersionID, types.CareerStructureCreateWrite{IdempotencyKey: uuid.NewString()})
	require.ErrorIs(t, err, types.ErrCareerStructureInvalid)
	run := uuid.NewString()
	_, err = svc.Generate(ctx, types.CareerJob, b.DocumentID, b.VersionID, types.CareerStructureCreateWrite{IdempotencyKey: uuid.NewString(), ExtractionRunID: &run})
	require.ErrorIs(t, err, types.ErrCareerStructureInvalid)
	_, err = svc.Get(ctx, "bad", 0)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	_, _, err = svc.List(ctx, types.CareerJob, b.DocumentID, b.VersionID, 101, 0)
	require.ErrorIs(t, err, types.ErrCareerStructureInvalid)
	_, _, err = svc.Revisions(ctx, uuid.NewString(), 20, -1)
	require.ErrorIs(t, err, types.ErrCareerStructureInvalid)
	repo.err = types.ErrCareerForbidden
	_, err = svc.Generate(ctx, types.CareerJob, b.DocumentID, b.VersionID, types.CareerStructureCreateWrite{IdempotencyKey: uuid.NewString()})
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	require.Zero(t, repo.createCalls)
	repo.err = nil
	repo.source.Basis.TextSHA256 = "invalid"
	_, err = svc.Generate(ctx, types.CareerJob, b.DocumentID, b.VersionID, types.CareerStructureCreateWrite{IdempotencyKey: uuid.NewString()})
	require.Error(t, err)
	require.NotContains(t, err.Error(), repo.source.Text)
	require.Zero(t, repo.createCalls)
	require.NotContains(t, structureEngineError(errors.New("PRIVATE SOURCE")).Error(), "PRIVATE SOURCE")
}

func TestCareerStructureServiceFileJobOptionalCanonicalRunBoundary(t *testing.T) {
	repo, ctx := structureFixture()
	svc := NewCareerStructureService(repo)
	basis := repo.source.Basis
	runID := uuid.NewString()
	parser := "career-private-docreader/v2"
	repo.source.Basis.SourceProvenance = "extracted_job"
	repo.source.Basis.ExtractionRunID = &runID
	repo.source.Basis.ParserVersion = &parser
	digest := sha256.Sum256([]byte("synthetic original PDF bytes"))
	repo.source.Basis.SourceSHA256 = hex.EncodeToString(digest[:])
	input := types.CareerStructureCreateWrite{IdempotencyKey: uuid.NewString(), ExtractionRunID: &runID}
	value, e := svc.Generate(ctx, types.CareerJob, basis.DocumentID, basis.VersionID, input)
	require.NoError(t, e)
	require.Equal(t, "extracted_job", value.Basis.SourceProvenance)
	require.Equal(t, runID, *repo.receivedRun)
	require.Equal(t, 1, repo.createCalls)
	for _, bad := range []string{"", uuid.Nil.String(), "invalid", "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA"} {
		before := repo.basisCalls
		input.ExtractionRunID = &bad
		_, e = svc.Generate(ctx, types.CareerJob, basis.DocumentID, basis.VersionID, input)
		require.ErrorIs(t, e, types.ErrCareerStructureInvalid)
		require.Equal(t, before, repo.basisCalls)
	}
	// A canonical run is only a request, not proof: a repository/manual-source
	// rejection must propagate without silently treating parsed text as manual.
	input.ExtractionRunID = &runID
	repo.err = types.ErrCareerStructureInvalid
	before := repo.createCalls
	_, e = svc.Generate(ctx, types.CareerJob, basis.DocumentID, basis.VersionID, input)
	require.ErrorIs(t, e, types.ErrCareerStructureInvalid)
	require.Equal(t, before, repo.createCalls)
	manual, ctx := structureFixture()
	svc = NewCareerStructureService(manual)
	_, e = svc.Generate(ctx, types.CareerJob, manual.source.Basis.DocumentID, manual.source.Basis.VersionID, types.CareerStructureCreateWrite{IdempotencyKey: uuid.NewString()})
	require.NoError(t, e)
	require.Nil(t, manual.receivedRun)
	_, e = svc.Generate(ctx, types.CareerResume, basis.DocumentID, basis.VersionID, types.CareerStructureCreateWrite{IdempotencyKey: uuid.NewString()})
	require.ErrorIs(t, e, types.ErrCareerStructureInvalid)
}
