package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	model "github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type privateAgentKnowledge struct {
	interfaces.CareerKnowledgeService
	source      *types.CareerKnowledgeSource
	hit         types.CareerNativeIndexHit
	searches    int
	afterSearch func()
}

func (k *privateAgentKnowledge) Source(context.Context, string) (*types.CareerKnowledgeSource, error) {
	return k.source, nil
}
func (k *privateAgentKnowledge) Search(ctx context.Context, in types.CareerKnowledgeSearch) ([]types.CareerNativeIndexHit, error) {
	k.searches++
	if k.afterSearch != nil {
		k.afterSearch()
	}
	return []types.CareerNativeIndexHit{k.hit}, nil
}

type privateAgentRange struct {
	calls int
	hit   types.CareerNativeIndexHit
}

func (r *privateAgentRange) Read(context.Context, string, int64, int, int) (*types.CareerNativeIndexHit, error) {
	r.calls++
	return &r.hit, nil
}
func privateAgentFixture(t *testing.T) (context.Context, *CareerAgentTools, *privateAgentKnowledge, *privateAgentRange, types.CareerKnowledgeSearchSelection) {
	t.Helper()
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	basis := types.CareerStructureBasis{DocumentID: uuid.NewString(), VersionID: uuid.NewString(), DocumentKind: "job", TextSHA256: strings.Repeat("a", 64), SourceSHA256: strings.Repeat("a", 64), SourceProvenance: "provided_job_text", SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}
	id := uuid.NewString()
	k := &privateAgentKnowledge{source: &types.CareerKnowledgeSource{PolicyID: id, Generation: 1, Status: "active", Authority: "authorized", Source: &basis}, hit: types.CareerNativeIndexHit{PolicyID: id, Generation: 1, Source: basis, Evidence: types.CareerStructureEvidence{Start: 0, End: 2, Quote: "合成", QuoteSHA256: careerstructure.SHA256("合成"), Locators: []types.SourceLocator{}}, Score: 1}}
	r := &privateAgentRange{hit: k.hit}
	return ctx, NewCareerAgentTools(k, r, nil), k, r, types.CareerKnowledgeSearchSelection{PolicyID: id, Generation: 1}
}
func TestCareerAgentToolsPrivateBindingStrictArgumentsAndSourceLoss(t *testing.T) {
	ctx, f, k, r, selection := privateAgentFixture(t)
	selected := []types.CareerKnowledgeSearchSelection{selection}
	s, e := f.Bind(ctx, selected, nil)
	require.NoError(t, e)
	selected[0].PolicyID = uuid.NewString()
	require.Len(t, s.Definitions(), 2)
	for _, raw := range []string{`{"query":"PRIVATE","limit":"1"}`, `{"query":"PRIVATE","limit":1.0}`, `{"query":"PRIVATE","limit":null}`, `{"query":"PRIVATE","limit":1,"owner":"alice"}`, `{"query":"PRIVATE","query":"other","limit":1}`, `{"query":"PRIVATE","limit":1,"policy_id":"other"}`, `{"Query":"PRIVATE","limit":1}`} {
		v, e := s.Execute(ctx, CareerAgentSearchTool, json.RawMessage(raw))
		require.Nil(t, v)
		require.ErrorIs(t, e, ErrCareerAgentTool)
	}
	require.Zero(t, k.searches)
	for _, raw := range []string{`{"source":1,"start":0.0,"end":2}`, `{"source":1,"start":0,"end":513}`, `{"source":2,"start":0,"end":2}`, `{"source":1,"start":0,"end":2,"path":"/PRIVATE"}`} {
		_, e = s.Execute(ctx, CareerAgentReadTool, json.RawMessage(raw))
		require.Error(t, e)
	}
	require.Zero(t, r.calls)
	result, e := s.Execute(ctx, CareerAgentSearchTool, json.RawMessage(`{"query":"合成","limit":1}`))
	require.NoError(t, e)
	require.Contains(t, result.Output, "合成")
	require.Equal(t, 1, k.searches)
	_, e = s.Execute(ctx, CareerAgentReadTool, json.RawMessage(`{"source":1,"start":0,"end":2}`))
	require.NoError(t, e)
	require.Equal(t, 1, r.calls)
	for _, other := range []context.Context{types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "bob"}), types.WithExecutionTenant(ctx, 12), types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{FullAccess: true})} {
		v, e := s.Execute(other, CareerAgentSearchTool, json.RawMessage(`{"query":"PRIVATE","limit":1}`))
		require.Nil(t, v)
		require.ErrorIs(t, e, ErrCareerAgentTool)
	}
	k.afterSearch = func() { k.source.Authority = "revoked"; k.source.Source = nil }
	v, e := s.Execute(ctx, CareerAgentSearchTool, json.RawMessage(`{"query":"PRIVATE","limit":1}`))
	require.Nil(t, v)
	require.ErrorIs(t, e, ErrCareerAgentTool)
	v, e = s.Execute(ctx, CareerAgentReadTool, json.RawMessage(`{"source":1,"start":0,"end":2}`))
	require.Nil(t, v)
	require.Error(t, e)
	require.Equal(t, 1, r.calls)
}

type privateAgentQuery struct {
	interfaces.CareerVectorQueryService
	value *types.CareerVectorQueryResult
	reads int
}

func (q *privateAgentQuery) Result(context.Context, string) (*types.CareerVectorQueryResult, error) {
	q.reads++
	return q.value, nil
}
func TestCareerAgentToolsConfirmedQueryCannotExpandSourceSelection(t *testing.T) {
	ctx, f, k, _, selection := privateAgentFixture(t)
	id := uuid.NewString()
	q := &privateAgentQuery{value: &types.CareerVectorQueryResult{Available: true, Query: types.CareerVectorQueryView{ID: id, Status: "succeeded", Mode: "hybrid", Selections: []types.CareerKnowledgeSearchSelection{selection}, Sources: []types.CareerStructureBasis{*k.source.Source}}, Hits: []types.CareerVectorHit{{Citation: k.hit}}}}
	f.queries = q
	s, e := f.Bind(ctx, []types.CareerKnowledgeSearchSelection{selection}, []string{id})
	require.NoError(t, e)
	require.Len(t, s.Definitions(), 3)
	v, e := s.Execute(ctx, CareerAgentQueryTool, json.RawMessage(`{"query":1}`))
	require.NoError(t, e)
	require.Contains(t, v.Output, "合成")
	require.Equal(t, 2, q.reads)
	_, e = s.Execute(ctx, CareerAgentQueryTool, json.RawMessage(`{"query":2}`))
	require.Error(t, e)
	require.Equal(t, 2, q.reads)
	q.value.Query.Selections = append(q.value.Query.Selections, types.CareerKnowledgeSearchSelection{PolicyID: uuid.NewString(), Generation: 1})
	q.value.Query.Sources = append(q.value.Query.Sources, *k.source.Source)
	q.value.Hits = []types.CareerVectorHit{}
	_, e = f.Bind(ctx, []types.CareerKnowledgeSearchSelection{selection}, []string{id})
	require.Error(t, e, "even empty hits cannot authorize a query with an out-of-session source")
}

type answerReadyProbe struct {
	interfaces.CareerAnswerRepository
	err   error
	calls int
}

func (r *answerReadyProbe) Available(context.Context) error { r.calls++; return r.err }

type readyCredentialProbe struct {
	interfaces.CareerCredentialRepository
}

func (readyCredentialProbe) Resolve(context.Context, string) (*types.CareerCredentialMaterial, error) {
	return &types.CareerCredentialMaterial{CareerCredentialState: types.CareerCredentialState{Mode: "deployment"}}, nil
}

type readyModelProbe struct {
	interfaces.ModelService
	gets  int
	value *types.Model
}

func (m *readyModelProbe) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	m.gets++
	if !api.IsPrivateModelCall(ctx) {
		return nil, errors.New("missing private marker")
	}
	return m.value, nil
}

type knowledgeReadyProbe struct {
	interfaces.CareerKnowledgeRepository
}

func (knowledgeReadyProbe) Inspect(context.Context) (*types.CareerKnowledgeCapabilities, error) {
	return &types.CareerKnowledgeCapabilities{Available: true, Keyword: true, Reason: "ready"}, nil
}
func TestCareerKnowledgeReadinessReflectsActualDirectAnswerWithoutCycleOrSend(t *testing.T) {
	ctx, _, _, _, _ := privateAgentFixture(t)
	repo := &answerReadyProbe{}
	native := &readyModelProbe{value: &types.Model{ID: "allowed", TenantID: 11, Name: "gpt-4o", Status: types.ModelStatusActive, Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "http://127.0.0.1/v1", APIKey: "SYNTHETIC"}}}
	models := NewCareerPrivateModels(native, readyCredentialProbe{})
	readiness := NewCareerAnswerReadiness(repo, models, model.Config{Enabled: true, AllowedModelIDs: []string{"allowed"}})
	worker := &CareerNativeIndexMaintenance{}
	worker.running.Store(true)
	k := NewCareerKnowledgeService(knowledgeReadyProbe{}, nil, nil, worker, CareerKnowledgeConfig{Enabled: true}, nil, readiness)
	v, e := k.Capabilities(ctx)
	require.NoError(t, e)
	require.True(t, v.QuestionAnswering)
	require.Equal(t, 1, repo.calls)
	require.Equal(t, 1, native.gets)
	repo.err = types.ErrCareerNativeIndexUnavailable
	v, e = k.Capabilities(ctx)
	require.NoError(t, e)
	require.False(t, v.QuestionAnswering)
	require.True(t, v.Keyword)
	repo.err = nil
	worker.running.Store(false)
	v, e = k.Capabilities(ctx)
	require.NoError(t, e)
	require.False(t, v.QuestionAnswering)
	require.Equal(t, 2, repo.calls, "no answer discovery when retrieval itself is unavailable")
	off := NewCareerAnswerReadiness(repo, models, model.Config{})
	worker.running.Store(true)
	k = NewCareerKnowledgeService(knowledgeReadyProbe{}, nil, nil, worker, CareerKnowledgeConfig{Enabled: true}, nil, off)
	v, e = k.Capabilities(ctx)
	require.NoError(t, e)
	require.False(t, v.QuestionAnswering)
}
