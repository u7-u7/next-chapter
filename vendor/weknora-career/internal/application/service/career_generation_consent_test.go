package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/application/careerrewritemodel"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type consentIntents struct {
	interfaces.CareerGenerationIntentRepository
	view                     *types.CareerGenerationIntentView
	issue                    types.CareerGenerationIntentIssue
	confirm                  types.CareerGenerationIntentConfirm
	issueCalls, confirmCalls int
	err                      error
}

func (r *consentIntents) Issue(_ context.Context, v types.CareerGenerationIntentIssue) (*types.CareerGenerationIntentView, error) {
	r.issueCalls++
	r.issue = v
	return r.view, r.err
}
func (r *consentIntents) Get(context.Context, string, time.Time) (*types.CareerGenerationIntentView, error) {
	return r.view, r.err
}
func (r *consentIntents) Confirm(_ context.Context, v types.CareerGenerationIntentConfirm) (*types.CareerGenerationRun, error) {
	r.confirmCalls++
	r.confirm = v
	return &types.CareerGenerationRun{ID: "run", Status: types.CareerGenerationQueued}, r.err
}
func consentFixture() (*CareerGenerationConsentService, *consentIntents, *generationModels, context.Context) {
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	repo := &consentIntents{view: &types.CareerGenerationIntentView{ID: uuid.NewString(), CompositionID: uuid.NewString(), ModelID: "model"}}
	models := &generationModels{model: &types.Model{ID: "model", TenantID: 11, Name: "gpt-4o", Source: types.ModelSourceRemote, Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://api.openai.com/v1"}}}
	return NewCareerGenerationConsentService(repo, nil, models, careercompositionmodel.Config{Enabled: true, AllowedModelIDs: []string{"model"}}), repo, models, ctx
}
func TestCareerGenerationConsentServerDerivesBindings(t *testing.T) {
	s, r, m, ctx := consentFixture()
	_, e := s.Issue(ctx, r.view.CompositionID, 2, "model", "")
	require.NoError(t, e)
	require.Len(t, r.issue.ModelDigest, 64)
	require.Equal(t, "https://api.openai.com", r.issue.Destination)
	_, e = s.Confirm(ctx, r.view.ID, true, "11111111-1111-4111-8111-111111111111")
	require.NoError(t, e)
	require.Len(t, r.confirm.RequestKey, 64)
	require.True(t, r.confirm.Approved)
	require.Equal(t, r.issue.ModelDigest, r.confirm.CurrentModelDigest)
	require.Equal(t, 1, r.confirmCalls)
	m.model.Parameters.APIKey = "new-synthetic-key"
	_, e = s.Confirm(ctx, r.view.ID, true, "11111111-1111-4111-8111-111111111111")
	require.NoError(t, e)
	require.NotEqual(t, r.issue.ModelDigest, r.confirm.CurrentModelDigest, "repository must receive changed hash to reject")
}
func TestCareerGenerationConsentNoDefaultOrImplicitApproval(t *testing.T) {
	s, r, m, ctx := consentFixture()
	_, e := s.Confirm(ctx, r.view.ID, false, "key")
	require.ErrorIs(t, e, types.ErrCareerGenerationInvalid)
	require.Zero(t, m.calls)
	require.Zero(t, r.confirmCalls)
	s.config.Enabled = false
	_, e = s.Issue(ctx, r.view.CompositionID, 2, "model", "")
	require.ErrorIs(t, e, careercompositionmodel.Unavailable)
	require.Zero(t, r.issueCalls)
	_, e = s.Confirm(ctx, r.view.ID, true, "11111111-1111-4111-8111-111111111111")
	require.ErrorIs(t, e, careercompositionmodel.Unavailable)
	require.Zero(t, r.confirmCalls)
	s.config.Enabled = true
	r.err = types.ErrCareerNotFound
	_, e = s.Confirm(ctx, r.view.ID, true, "11111111-1111-4111-8111-111111111111")
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.Zero(t, m.calls)
	_, e = s.Issue(context.Background(), r.view.CompositionID, 2, "model", "")
	require.Error(t, e)
	require.Zero(t, r.issueCalls)
}

func TestCareerGenerationConsentReasonOptionReachesImmutableIssue(t *testing.T) {
	service, repo, models, ctx := consentFixture()
	service.rewriteConfig = careerrewritemodel.Config{Enabled: true, AllowedModelIDs: []string{"model"}}
	options := types.CareerRewriteOptions{Operation: types.CareerGenerationRewrite, RewriteTargetIDs: []string{uuid.NewString()}, IncludeRewriteReason: true}
	_, e := service.Issue(ctx, repo.view.CompositionID, 2, "model", "", options)
	require.NoError(t, e)
	require.True(t, repo.issue.IncludeRewriteReason)
	require.Equal(t, options.RewriteTargetIDs, repo.issue.RewriteTargetIDs)
	calls := models.calls
	_, e = service.Issue(ctx, repo.view.CompositionID, 2, "model", "", types.CareerRewriteOptions{IncludeRewriteReason: true})
	require.ErrorIs(t, e, types.ErrCareerGenerationInvalid)
	require.Equal(t, calls, models.calls)
}
