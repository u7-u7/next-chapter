//go:build career_native_index

package repository_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestCareerAgentToolsNativeOwnerEvidenceRevocationAndGlobalReadiness(t *testing.T) {
	var modelCalls atomic.Int32
	f := newAnswerHTTPRig(t, func(w http.ResponseWriter, r *http.Request) { modelCalls.Add(1); w.WriteHeader(500) })
	cap, e := f.knowledge.Capabilities(f.ctx)
	require.NoError(t, e)
	require.True(t, cap.Keyword)
	require.True(t, cap.QuestionAnswering, "global direct-answer readiness follows actual owner storage/model/retrieval")
	ranges := repository.NewCareerKnowledgeRangeRepository(f.db)
	factory := service.NewCareerAgentTools(f.knowledge, ranges, nil)
	set, e := factory.Bind(f.ctx, []types.CareerKnowledgeSearchSelection{{PolicyID: f.policy, Generation: 1}}, nil)
	require.NoError(t, e)
	for _, definition := range set.Definitions() {
		require.NotContains(t, definition.Name, "search_knowledge")
		require.NotContains(t, string(definition.Parameters), "owner")
		require.NotContains(t, string(definition.Parameters), "knowledge_base_id")
	}
	search, e := set.Execute(f.ctx, service.CareerAgentSearchTool, json.RawMessage(`{"query":"quasar","limit":2}`))
	require.NoError(t, e)
	require.Contains(t, search.Output, "quasar")
	read, e := set.Execute(f.ctx, service.CareerAgentReadTool, json.RawMessage(`{"source":1,"start":3,"end":9}`))
	require.NoError(t, e)
	var citation struct {
		Source   int                        `json:"source"`
		Citation types.CareerNativeIndexHit `json:"citation"`
	}
	require.NoError(t, json.Unmarshal([]byte(read.Output), &citation))
	require.Equal(t, 1, citation.Source)
	require.Equal(t, "quasar", citation.Citation.Evidence.Quote)
	require.Equal(t, 3, citation.Citation.Evidence.Start)
	require.Equal(t, 9, citation.Citation.Evidence.End)
	require.Equal(t, answerDigest("quasar"), citation.Citation.Evidence.QuoteSHA256)
	for _, other := range []context.Context{types.WithPrincipal(f.ctx, types.Principal{Type: types.PrincipalWebUser, ID: "bob"}), types.WithExecutionTenant(f.ctx, 12), types.WithTenantAPIKeyScope(f.ctx, types.TenantAPIKeyScope{FullAccess: true})} {
		v, e := set.Execute(other, service.CareerAgentReadTool, json.RawMessage(`{"source":1,"start":3,"end":9}`))
		require.Nil(t, v)
		require.ErrorIs(t, e, service.ErrCareerAgentTool)
	}
	for _, raw := range []string{`{"source":1,"start":3,"end":9,"owner":"bob"}`, `{"source":1,"start":3.0,"end":9}`, `{"source":1,"start":3,"end":9,"url":"https://outside.invalid"}`, `{"source":1,"start":3,"start":4,"end":9}`, `{"source":2,"start":3,"end":9}`} {
		v, e := set.Execute(f.ctx, service.CareerAgentReadTool, json.RawMessage(raw))
		require.Nil(t, v)
		require.ErrorIs(t, e, service.ErrCareerAgentTool)
	}
	_, e = repository.NewCareerNativePrivateRepository(f.db).TombstonePolicy(f.ctx, f.policy, 1)
	require.NoError(t, e)
	v, e := set.Execute(f.ctx, service.CareerAgentReadTool, json.RawMessage(`{"source":1,"start":3,"end":9}`))
	require.Nil(t, v)
	require.ErrorIs(t, e, service.ErrCareerAgentTool)
	require.Zero(t, modelCalls.Load())
	var reservations int64
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Count(&reservations).Error)
	require.Zero(t, reservations, "local tools and readiness never consume provider quota")
}
