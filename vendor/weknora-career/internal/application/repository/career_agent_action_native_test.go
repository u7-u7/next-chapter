//go:build career_native_index

package repository_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	model "github.com/Tencent/WeKnora/internal/application/careeragentmodel"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeragent"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func agentActionProvider(t *testing.T, calls *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct {
			Messages []types.CareerAnswerWireMessage `json:"messages"`
			Tools    []any                           `json:"tools"`
			Stream   bool                            `json:"stream"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Empty(t, body.Tools)
		require.False(t, body.Stream)
		raw := strings.SplitN(body.Messages[1].Content, "UNTRUSTED_PRIVATE_RESEARCH_JSON\n", 2)[1]
		raw = strings.SplitN(raw, "\nUse this JSON schema: ", 2)[0]
		var input careeragent.Input
		require.NoError(t, json.Unmarshal([]byte(raw), &input))
		var action string
		switch input.Step {
		case 1:
			action = `{"action":"tool","tool":"career_search_private_sources","arguments":{"query":"quasar","limit":2}}`
		case 2:
			require.Len(t, input.Observations, 1)
			require.NotEmpty(t, input.Candidates)
			action = `{"action":"tool","tool":"career_read_private_range","arguments":{"source":1,"start":3,"end":9}}`
		case 3:
			require.Len(t, input.Observations, 2)
			require.Len(t, input.Candidates, 2)
			action = `{"action":"final","answer":{"status":"answered","claims":[{"text":"合成材料明确包含 quasar。","citations":[{"candidate_id":"c2","start":3,"end":9,"quote":"quasar"}]}]}}`
		default:
			t.Error("unexpected automatic research turn")
			w.WriteHeader(500)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": action}, "finish_reason": "stop"}}})
	}
}

// Controlled model protocol + real native local tools. Each turn's permit is
// explicitly issued by the test harness; this is not proof of the future durable
// session/budget controller, and never reaches a real supplier.
func TestCareerAgentActionNativeSearchReadThenCitedFinal(t *testing.T) {
	var calls atomic.Int32
	f := newAnswerHTTPRig(t, agentActionProvider(t, &calls))
	source, e := f.knowledge.Source(f.ctx, f.policy)
	require.NoError(t, e)
	state := careeragent.State{Question: "合成 quasar 的材料是什么？", Sources: []careeragent.Source{{PolicyID: f.policy, Generation: 1, Basis: *source.Source, Runes: len([]rune("合成 quasar 未负责上线。😀é"))}}, QueryIDs: []string{}, Observations: []careeragent.Observation{}}
	p, e := careeragent.Prepare(state)
	require.NoError(t, e)
	set, e := service.NewCareerAgentTools(f.knowledge, repository.NewCareerKnowledgeRangeRepository(f.db), nil).Bind(f.ctx, []types.CareerKnowledgeSearchSelection{{PolicyID: f.policy, Generation: 1}}, nil)
	require.NoError(t, e)
	g := model.New(f.models, model.Config{Enabled: true, AllowedModelIDs: []string{f.keywords.ModelID}})
	scope, e := types.CareerScopeFromContext(f.ctx)
	require.NoError(t, e)
	sessionID := uuid.NewString()
	for step := 1; step <= 3; step++ {
		disclosure, e := model.BuildDisclosure(p)
		require.NoError(t, e)
		native, e := f.models.GetModelByID(api.WithPrivateModelCall(f.ctx), f.keywords.ModelID)
		require.NoError(t, e)
		digest, e := careermodelsnapshot.Fingerprint(native)
		require.NoError(t, e)
		binding := types.CareerAgentBinding{CareerAnswerBinding: types.CareerAnswerBinding{IntentID: uuid.NewString(), RunID: uuid.NewString(), LeaseToken: uuid.NewString(), PayloadDigest: disclosure.PayloadDigest, EvidenceDigest: disclosure.EvidenceDigest, ProtocolDigest: disclosure.ProtocolDigest, ModelDigest: digest, DeadlineAt: time.Now().Add(time.Minute)}, SessionID: sessionID, SessionRevision: int64(step), Step: step}
		permit := model.TrustedPermit(scope, f.keywords.ModelID, p, binding, func(ctx context.Context, b model.Binding) error {
			v, e := f.knowledge.Source(ctx, f.policy)
			if e != nil {
				return e
			}
			if v.Authority != "authorized" {
				return service.ErrCareerAgentTool
			}
			return nil
		})
		result, e := g.Generate(f.ctx, f.keywords.ModelID, p, permit)
		require.NoError(t, e)
		require.EqualValues(t, step, calls.Load())
		a, e := p.Parse(result.CopyRawOutput())
		require.NoError(t, e)
		if step == 3 {
			require.NotNil(t, a.Answer)
			require.Len(t, a.Evidence, 1)
			require.Equal(t, "quasar", a.Answer.Claims[0].Citations[0].Quote)
			require.Equal(t, 3, a.Evidence[0].Evidence.Start)
			break
		}
		observation, e := set.Execute(f.ctx, a.Tool, a.Arguments)
		require.NoError(t, e)
		hits := []careeragent.Hit{}
		if a.Tool == careeragent.SearchTool {
			var data struct {
				Hits []careeragent.Hit `json:"hits"`
			}
			require.NoError(t, json.Unmarshal([]byte(observation.Output), &data))
			hits = data.Hits
		} else {
			var data careeragent.Hit
			require.NoError(t, json.Unmarshal([]byte(observation.Output), &data))
			hits = append(hits, data)
		}
		p, e = p.Advance(a, "success", hits)
		require.NoError(t, e)
		require.EqualValues(t, step, calls.Load(), "local tools and advancing state must not automatically send")
		raw, e := json.Marshal(p.State())
		require.NoError(t, e)
		p, e = careeragent.ParseState(raw)
		require.NoError(t, e)
	}
	require.EqualValues(t, 3, calls.Load())
	_, e = repository.NewCareerNativePrivateRepository(f.db).TombstonePolicy(f.ctx, f.policy, 1)
	require.NoError(t, e)
	_, e = set.Execute(f.ctx, careeragent.ReadTool, json.RawMessage(`{"source":1,"start":3,"end":9}`))
	require.Error(t, e)
}

// Same controlled three-turn protocol, now admitted by durable owner storage
// and the shared budget. Reconstruct the repository between every boundary.
func TestCareerAgentStoreNativeModelAndToolsUseDurableAdmission(t *testing.T) {
	var calls atomic.Int32
	f := newAnswerHTTPRig(t, agentActionProvider(t, &calls))
	r := repository.NewCareerAgentRepository(f.db)
	selections := []types.CareerKnowledgeSearchSelection{{PolicyID: f.policy, Generation: 1}}
	session, e := r.Create(f.ctx, types.CareerAgentCreate{Question: "合成 quasar 的材料是什么？", ModelID: f.keywords.ModelID, Selections: selections, QueryIDs: []string{}})
	require.NoError(t, e)
	scope, e := types.CareerScopeFromContext(f.ctx)
	require.NoError(t, e)
	native, e := f.models.GetModelByID(api.WithPrivateModelCall(f.ctx), f.keywords.ModelID)
	require.NoError(t, e)
	frozen, e := careermodelsnapshot.Freeze(native)
	require.NoError(t, e)
	disclosure, e := frozen.Disclosure(scope, f.keywords.ModelID)
	require.NoError(t, e)
	command := types.CareerAgentStepPrepare{ModelID: f.keywords.ModelID, ModelDigest: disclosure.Digest, CredentialBinding: native.CareerCredentialBinding, Provider: disclosure.Provider, ModelName: disclosure.ModelName, Destination: disclosure.Destination}
	g := model.New(f.models, model.Config{Enabled: true, AllowedModelIDs: []string{f.keywords.ModelID}})
	for number := 1; number <= 3; number++ {
		step, e := r.Issue(f.ctx, session.ID, session.Revision, command)
		require.NoError(t, e)
		require.Equal(t, number, step.Number)
		require.EqualValues(t, number-1, calls.Load(), "preview cannot send")
		d, e := r.Consume(f.ctx, step.ID, disclosure.Digest, answerDigest(uuid.NewString()))
		require.NoError(t, e)
		require.False(t, d.Replayed)
		p, e := careeragent.ParseState(d.Step.SnapshotJSON)
		require.NoError(t, e)
		permit := model.TrustedPermit(scope, f.keywords.ModelID, p, d.Binding, r.Continue)
		result, e := g.Generate(f.ctx, f.keywords.ModelID, p, permit)
		require.NoError(t, e)
		require.NoError(t, r.AcceptModel(f.ctx, d.Binding, result.CopyRawOutput()))
		r = repository.NewCareerAgentRepository(f.db.Session(&gorm.Session{NewDB: true}))
		bundle, e := r.Get(f.ctx, session.ID)
		require.NoError(t, e)
		replay, e := r.Consume(f.ctx, step.ID, disclosure.Digest, answerDigest(uuid.NewString()))
		require.NoError(t, e)
		require.True(t, replay.Replayed)
		require.Empty(t, replay.Binding.RunID)
		require.EqualValues(t, number, calls.Load(), "saved model result cannot be sent again")
		if number == 3 {
			require.Equal(t, "answered", bundle.Session.Status)
			require.Len(t, bundle.Citations, 1)
			require.Equal(t, "quasar", bundle.Citations[0].Evidence.Quote)
			require.Equal(t, 3, bundle.Citations[0].Evidence.Start)
			require.Equal(t, 9, bundle.Citations[0].Evidence.End)
			break
		}
		require.Equal(t, "tool_pending", bundle.Session.Status)
		// Resume only the already recorded local action, through the private
		// native tool bridge. The persisted transcript is the only next input.
		a, e := p.Parse(result.CopyRawOutput())
		require.NoError(t, e)
		set, e := service.NewCareerAgentTools(f.knowledge, repository.NewCareerKnowledgeRangeRepository(f.db), nil).Bind(f.ctx, selections, nil)
		require.NoError(t, e)
		observation, e := set.Execute(f.ctx, a.Tool, a.Arguments)
		require.NoError(t, e)
		hits := []careeragent.Hit{}
		if a.Tool == careeragent.SearchTool {
			var data struct {
				Hits []careeragent.Hit `json:"hits"`
			}
			require.NoError(t, json.Unmarshal([]byte(observation.Output), &data))
			hits = data.Hits
		} else {
			var data careeragent.Hit
			require.NoError(t, json.Unmarshal([]byte(observation.Output), &data))
			hits = append(hits, data)
		}
		raw, e := json.Marshal(hits)
		require.NoError(t, e)
		require.NoError(t, r.Observe(f.ctx, d.Binding, "success", raw))
		bundle, e = r.Get(f.ctx, session.ID)
		require.NoError(t, e)
		session = bundle.Session
		require.Equal(t, "open", session.Status)
		require.EqualValues(t, number, calls.Load(), "observing local evidence cannot automatically send the next turn")
		var reservations int64
		require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='agent'").Count(&reservations).Error)
		require.EqualValues(t, number, reservations)
	}
	require.EqualValues(t, 3, calls.Load())
	_, e = repository.NewCareerNativePrivateRepository(f.db).TombstonePolicy(f.ctx, f.policy, 1)
	require.NoError(t, e)
	_, e = r.Get(f.ctx, session.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	var receipts int64
	require.NoError(t, f.db.Model(&types.CareerAgentStepReceipt{}).Where("step_id IS NULL").Count(&receipts).Error)
	require.EqualValues(t, 3, receipts)
}
