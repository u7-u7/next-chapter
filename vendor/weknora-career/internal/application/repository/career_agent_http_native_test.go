//go:build career_native_index

package repository_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	model "github.com/Tencent/WeKnora/internal/application/careeragentmodel"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeragent"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const agentHTTPBase = "/api/v1/career/knowledge/research"

func agentHTTPService(t *testing.T, f answerHTTPRig) *service.CareerAgentService {
	t.Helper()
	return service.NewCareerAgentService(repository.NewCareerAgentRepository(f.db), f.models, f.knowledge, service.NewCareerAgentTools(f.knowledge, repository.NewCareerKnowledgeRangeRepository(f.db), nil), model.Config{Enabled: true, AllowedModelIDs: []string{f.keywords.ModelID}, Timeout: 5 * time.Second})
}
func agentHTTPRoutes(f answerHTTPRig, s *service.CareerAgentService) {
	h := handler.NewCareerAgentHandler(s)
	r := f.router
	r.GET(agentHTTPBase+"/capabilities", h.Capabilities)
	r.GET(agentHTTPBase, h.Recent)
	r.POST(agentHTTPBase, h.Create)
	r.GET(agentHTTPBase+"/:research_id", h.View)
	r.POST(agentHTTPBase+"/:research_id/preview", h.Preview)
	r.POST(agentHTTPBase+"/:research_id/cancel", h.Cancel)
	r.DELETE(agentHTTPBase+"/:research_id", h.Delete)
	r.GET(agentHTTPBase+"/:research_id/steps/:step_id", h.Step)
	r.POST(agentHTTPBase+"/:research_id/steps/:step_id/confirm", h.Send)
	r.POST(agentHTTPBase+"/:research_id/steps/:step_id/resume", h.Resume)
}
func agentHTTPView(t *testing.T, out *httptest.ResponseRecorder, status int) *types.CareerAgentView {
	t.Helper()
	require.Equal(t, status, out.Code, out.Body.String())
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	require.NotContains(t, out.Body.String(), "SYNTHETIC-ANSWER-KEY")
	for _, field := range []string{`"tenant_id":`, `"subject_id":`, `"lease_token":`, `"request_key":`, `"credential_binding":`, `"model_digest":`, `"snapshot_json":`} {
		require.NotContains(t, out.Body.String(), field)
	}
	if status != 200 && status != 201 {
		return nil
	}
	var data struct {
		Data types.CareerAgentView `json:"data"`
	}
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &data))
	return &data.Data
}
func agentHTTPCreate(t *testing.T, f answerHTTPRig) *types.CareerAgentView {
	t.Helper()
	raw, e := json.Marshal(types.CareerAgentStart{Question: "合成 quasar 的材料是什么？", ModelID: f.keywords.ModelID, Selections: f.keywords.Selections, QueryIDs: []string{}})
	require.NoError(t, e)
	return agentHTTPView(t, f.request(f.ctx, "POST", agentHTTPBase, string(raw)), 201)
}
func agentHTTPPreview(t *testing.T, f answerHTTPRig, v *types.CareerAgentView) *types.CareerAgentView {
	t.Helper()
	return agentHTTPView(t, f.request(f.ctx, "POST", agentHTTPBase+"/"+v.ID+"/preview", fmt.Sprintf(`{"expected_revision":%d}`, v.Revision)), 201)
}
func TestCareerAgentHTTPNativeThreeTurnsExactDisclosureHistoryAndDelete(t *testing.T) {
	var calls atomic.Int32
	sent := make(chan []types.CareerAnswerWireMessage, 3)
	f := newAnswerHTTPRig(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer SYNTHETIC-ANSWER-KEY", r.Header.Get("Authorization"))
		raw, e := io.ReadAll(r.Body)
		require.NoError(t, e)
		var body struct {
			Messages []types.CareerAnswerWireMessage `json:"messages"`
		}
		require.NoError(t, json.Unmarshal(raw, &body))
		sent <- body.Messages
		r.Body = io.NopCloser(bytes.NewReader(raw))
		agentActionProvider(t, &calls).ServeHTTP(w, r)
	})
	agentHTTPRoutes(f, agentHTTPService(t, f))
	v := agentHTTPCreate(t, f)
	require.Nil(t, v.Head)
	require.Empty(t, v.Steps)
	require.EqualValues(t, 1, v.Revision)
	require.Zero(t, calls.Load())
	path := agentHTTPBase + "/" + v.ID
	bob := types.WithPrincipal(f.ctx, types.Principal{Type: types.PrincipalWebUser, ID: "bob"})
	other := context.WithValue(f.ctx, types.TenantIDContextKey, uint64(12))
	for _, ctx := range []context.Context{bob, other} {
		agentHTTPView(t, f.request(ctx, "GET", path, ""), 404)
	}
	var firstID string
	for number := 1; number <= 3; number++ {
		v = agentHTTPPreview(t, f, v)
		require.NotNil(t, v.Head)
		require.Equal(t, number, v.Head.Number)
		require.Len(t, v.Head.Messages, 2)
		require.EqualValues(t, number-1, calls.Load())
		if number == 1 {
			firstID = v.Head.ID
		}
		head := v.Head
		body := fmt.Sprintf(`{"approved":true,"expected_revision":%d,"idempotency_key":"%s"}`, v.Revision, uuid.NewString())
		confirm := path + "/steps/" + head.ID + "/confirm"
		v = agentHTTPView(t, f.request(f.ctx, "POST", confirm, body), 200)
		require.Equal(t, head.Messages, <-sent)
		require.EqualValues(t, number, calls.Load())
		require.Equal(t, "succeeded", v.Head.Status)
		if number < 3 {
			require.Equal(t, "open", v.Status)
			require.Equal(t, "success", v.Head.Outcome)
			require.NotEmpty(t, v.Head.Observed)
		} else {
			require.Equal(t, "answered", v.Status)
			require.Len(t, v.Citations, 1)
			require.Equal(t, "quasar", v.Citations[0].Evidence.Quote)
			require.Equal(t, 3, v.Citations[0].Evidence.Start)
		}
		agentHTTPView(t, f.request(f.ctx, "POST", confirm, body), 200)
		require.EqualValues(t, number, calls.Load())
	}
	var row types.CareerAgentStepView
	var stepEnvelope struct {
		Data *types.CareerAgentStepView `json:"data"`
	}
	out := f.request(f.ctx, "GET", path+"/steps/"+firstID, "")
	require.Equal(t, 200, out.Code)
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &stepEnvelope))
	row = *stepEnvelope.Data
	require.Equal(t, 1, row.Number)
	require.Len(t, row.Messages, 2)
	agentHTTPView(t, f.request(bob, "GET", path+"/steps/"+firstID, ""), 404)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='agent'").Count(&count).Error)
	require.EqualValues(t, 3, count)
	agentHTTPView(t, f.request(f.ctx, "DELETE", path, `{"expected_revision":1}`), 409)
	out = f.request(f.ctx, "DELETE", path, fmt.Sprintf(`{"expected_revision":%d}`, v.Revision))
	require.Equal(t, 200, out.Code)
	agentHTTPView(t, f.request(f.ctx, "GET", path, ""), 404)
	require.NoError(t, f.db.Model(&types.CareerAgentStepReceipt{}).Where("step_id IS NULL").Count(&count).Error)
	require.EqualValues(t, 3, count)
	require.EqualValues(t, 3, calls.Load())
}
func TestCareerAgentHTTPNativeStrictConsentCASAndIndependentDisable(t *testing.T) {
	var calls atomic.Int32
	f := newAnswerHTTPRig(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(500) })
	agentHTTPRoutes(f, agentHTTPService(t, f))
	valid := fmt.Sprintf(`{"question":"q","model_id":"%s","selections":[{"policy_id":"%s","generation":1}],"query_ids":[]}`, f.keywords.ModelID, f.policy)
	for _, body := range []string{`{"owner":"bob"}`, strings.Replace(valid, `"query_ids":[]`, `"query_ids":null`, 1), strings.Replace(valid, `"query_ids":[]`, `"query_ids":[],"owner":"bob"`, 1), strings.Replace(valid, `"generation":1`, `"generation":1,"url":"https://outside.invalid"`, 1), strings.Replace(valid, `"question":"q"`, `"question":"q","question":"other"`, 1)} {
		agentHTTPView(t, f.request(f.ctx, "POST", agentHTTPBase, body), 422)
	}
	v := agentHTTPCreate(t, f)
	path := agentHTTPBase + "/" + v.ID
	v = agentHTTPPreview(t, f, v)
	agentHTTPView(t, f.request(f.ctx, "POST", path+"/preview", `{"expected_revision":1}`), 409)
	confirm := path + "/steps/" + v.Head.ID + "/confirm"
	for _, body := range []string{`{"approved":false,"expected_revision":2,"idempotency_key":"` + uuid.NewString() + `"}`, `{"approved":true,"expected_revision":2,"idempotency_key":"` + uuid.NewString() + `","lease_token":"fake"}`, `{"approved":true,"expected_revision":2.0,"idempotency_key":"` + uuid.NewString() + `"}`, `{"approved":true,"expected_revision":null,"idempotency_key":"` + uuid.NewString() + `"}`} {
		agentHTTPView(t, f.request(f.ctx, "POST", confirm, body), 422)
	}
	require.Zero(t, calls.Load())
	disabled := service.NewCareerAgentService(repository.NewCareerAgentRepository(f.db), f.models, f.knowledge, nil, model.Config{})
	_, e := disabled.Send(f.ctx, v.ID, v.Head.ID, v.Revision, true, uuid.NewString())
	require.ErrorIs(t, e, types.ErrCareerNativeIndexUnavailable)
	require.Zero(t, calls.Load())
	got, e := disabled.View(f.ctx, v.ID)
	require.NoError(t, e)
	require.Equal(t, "awaiting_consent", got.Head.Status)
	_, e = disabled.Cancel(f.ctx, v.ID, v.Revision)
	require.NoError(t, e)
	require.Zero(t, calls.Load())
	var n int64
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='agent'").Count(&n).Error)
	require.Zero(t, n)
}

func TestCareerAgentHTTPNativeResumeSavedLocalActionNeverSends(t *testing.T) {
	var calls atomic.Int32
	f := newAnswerHTTPRig(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(500) })
	before := agentHTTPService(t, f)
	v, e := before.Create(f.ctx, types.CareerAgentStart{Question: "合成 quasar", ModelID: f.keywords.ModelID, Selections: f.keywords.Selections, QueryIDs: []string{}})
	require.NoError(t, e)
	v, e = before.Preview(f.ctx, v.ID, v.Revision)
	require.NoError(t, e)
	r := repository.NewCareerAgentRepository(f.db)
	bundle, e := r.Get(f.ctx, v.ID)
	require.NoError(t, e)
	row := bundle.Steps[0]
	d, e := r.Consume(f.ctx, row.ID, row.ModelDigest, answerDigest(uuid.NewString()))
	require.NoError(t, e)
	// Controlled crash fixture: persist the validated action through the real
	// admission/receipt guards, then discard the original service instance.
	require.NoError(t, r.AcceptModel(f.ctx, d.Binding, []byte(`{"action":"tool","tool":"career_read_private_range","arguments":{"source":1,"start":3,"end":9}}`)))
	agentHTTPRoutes(f, agentHTTPService(t, f))
	path := agentHTTPBase + "/" + v.ID + "/steps/" + row.ID + "/resume"
	got := agentHTTPView(t, f.request(f.ctx, "POST", path, fmt.Sprintf(`{"expected_revision":%d}`, v.Revision)), 200)
	require.Equal(t, "open", got.Status)
	require.Equal(t, "success", got.Head.Outcome)
	require.Contains(t, string(got.Head.Observed), "quasar")
	require.Zero(t, calls.Load())
	agentHTTPView(t, f.request(f.ctx, "POST", path, fmt.Sprintf(`{"expected_revision":%d}`, v.Revision)), 200)
	require.Zero(t, calls.Load())
	var count int64
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='agent'").Count(&count).Error)
	require.EqualValues(t, 1, count)
}

type agentInterruptedRange struct{ entered chan struct{} }

func (r *agentInterruptedRange) Read(ctx context.Context, _ string, _ int64, _, _ int) (*types.CareerNativeIndexHit, error) {
	close(r.entered)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestCareerAgentHTTPNativeClientDisconnectPreservesKnownLocalAction(t *testing.T) {
	var calls atomic.Int32
	f := newAnswerHTTPRig(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": `{"action":"tool","tool":"career_read_private_range","arguments":{"source":1,"start":3,"end":9}}`}, "finish_reason": "stop"}}})
	})
	blocked := &agentInterruptedRange{entered: make(chan struct{})}
	svc := service.NewCareerAgentService(repository.NewCareerAgentRepository(f.db), f.models, f.knowledge, service.NewCareerAgentTools(f.knowledge, blocked, nil), model.Config{Enabled: true, AllowedModelIDs: []string{f.keywords.ModelID}})
	agentHTTPRoutes(f, svc)
	v := agentHTTPPreview(t, f, agentHTTPCreate(t, f))
	request, cancel := context.WithCancel(f.ctx)
	defer cancel()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- f.request(request, "POST", agentHTTPBase+"/"+v.ID+"/steps/"+v.Head.ID+"/confirm", fmt.Sprintf(`{"approved":true,"expected_revision":%d,"idempotency_key":"%s"}`, v.Revision, uuid.NewString()))
	}()
	select {
	case <-blocked.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("validated model action did not reach local tool")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("disconnected request did not release local execution")
	}
	// The model result was already durable. A disconnected caller must not turn
	// this known local action into an invitation to resend the model request.
	restarted := agentHTTPService(t, f)
	saved, e := restarted.View(f.ctx, v.ID)
	require.NoError(t, e)
	require.Equal(t, "tool_pending", saved.Status)
	require.Equal(t, "tool_pending", saved.Head.Status)
	require.EqualValues(t, 1, calls.Load())
	got, e := restarted.Resume(f.ctx, v.ID, v.Head.ID, v.Revision)
	require.NoError(t, e)
	require.Equal(t, "open", got.Status)
	require.Equal(t, "success", got.Head.Outcome)
	require.Contains(t, string(got.Head.Observed), "quasar")
	require.EqualValues(t, 1, calls.Load())
	var count int64
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='agent'").Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestCareerAgentHTTPNativeWatchCancelsLateRevocationAndNoOutput(t *testing.T) {
	for _, mode := range []string{"source", "cancel", "credential", "preference"} {
		t.Run(mode, func(t *testing.T) {
			entered, release, cancelled := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var stop sync.Once
			var calls atomic.Int32
			f := newAnswerHTTPRig(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				close(entered)
				select {
				case <-r.Context().Done():
					close(cancelled)
				case <-release:
				}
				_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{\"action\":\"final\",\"answer\":{\"status\":\"insufficient_evidence\",\"claims\":[]}}"},"finish_reason":"stop"}]}`))
			})
			t.Cleanup(func() { stop.Do(func() { close(release) }) })
			agentHTTPRoutes(f, agentHTTPService(t, f))
			v := agentHTTPPreview(t, f, agentHTTPCreate(t, f))
			path := agentHTTPBase + "/" + v.ID
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				done <- f.request(f.ctx, "POST", path+"/steps/"+v.Head.ID+"/confirm", fmt.Sprintf(`{"approved":true,"expected_revision":%d,"idempotency_key":"%s"}`, v.Revision, uuid.NewString()))
			}()
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("research model did not start")
			}
			switch mode {
			case "source":
				_, e := repository.NewCareerNativePrivateRepository(f.db).TombstonePolicy(f.ctx, f.policy, 1)
				require.NoError(t, e)
			case "cancel":
				got := agentHTTPView(t, f.request(f.ctx, "POST", path+"/cancel", fmt.Sprintf(`{"expected_revision":%d}`, v.Revision)), 200)
				require.Equal(t, "cancelled", got.Status)
			case "credential":
				out := f.request(f.ctx, "PUT", "/api/v1/career/model-credentials/"+f.keywords.ModelID, `{"expected_revision":0,"mode":"blocked","api_key":""}`)
				require.Equal(t, 200, out.Code, out.Body.String())
			case "preference":
				prefs := repository.NewCareerPreferencesRepository(f.db)
				p, e := prefs.Get(f.ctx)
				require.NoError(t, e)
				p.Preferences.AllowModelTransmission = false
				_, e = prefs.Put(f.ctx, types.CareerPreferenceWrite{ExpectedRevision: p.Preferences.Revision, CareerPreferenceFields: p.Preferences.CareerPreferenceFields})
				require.NoError(t, e)
			}
			select {
			case <-cancelled:
			case <-time.After(3 * time.Second):
				t.Error("durable fence did not cancel in-flight native request")
			}
			stop.Do(func() { close(release) })
			select {
			case out := <-done:
				if mode == "source" {
					agentHTTPView(t, out, 404)
				} else {
					got := agentHTTPView(t, out, 200)
					require.Contains(t, []string{"unknown", "cancelled"}, got.Status)
					require.JSONEq(t, `null`, string(got.Head.Output))
					require.Empty(t, got.Citations)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("research request did not finish after invalidation")
			}
			require.EqualValues(t, 1, calls.Load())
			var count int64
			require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='agent'").Count(&count).Error)
			require.EqualValues(t, 1, count)
		})
	}
}

func TestCareerAgentHTTPNativeUnknownAndMalformedOutputNeverResend(t *testing.T) {
	for _, mode := range []string{"provider", "invalid-output"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			f := newAnswerHTTPRig(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if mode == "provider" {
					w.WriteHeader(500)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": `{"action":"tool","tool":"shell","arguments":{"command":"echo invalid"}}`}, "finish_reason": "stop"}}})
			})
			agentHTTPRoutes(f, agentHTTPService(t, f))
			v := agentHTTPPreview(t, f, agentHTTPCreate(t, f))
			path := agentHTTPBase + "/" + v.ID + "/steps/" + v.Head.ID
			body := fmt.Sprintf(`{"approved":true,"expected_revision":%d,"idempotency_key":"%s"}`, v.Revision, uuid.NewString())
			got := agentHTTPView(t, f.request(f.ctx, "POST", path+"/confirm", body), 200)
			require.Equal(t, "unknown", got.Status)
			require.True(t, got.Head.DeliveryMayHaveOccurred)
			require.JSONEq(t, `null`, string(got.Head.Output))
			agentHTTPView(t, f.request(f.ctx, "POST", path+"/confirm", body), 200)
			agentHTTPView(t, f.request(f.ctx, "POST", path+"/resume", fmt.Sprintf(`{"expected_revision":%d}`, v.Revision)), 200)
			require.EqualValues(t, 1, calls.Load())
		})
	}
}

func TestCareerAgentHTTPNativeConfirmedVectorAndHybridQueryWithoutEmbeddingResend(t *testing.T) {
	for _, mode := range []string{"vector", "hybrid"} {
		t.Run(mode, func(t *testing.T) {
			var embeddings, chats atomic.Int32
			f := newEmbeddingHTTPRig(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/embeddings") {
					embeddings.Add(1)
					var body struct {
						Input []string `json:"input"`
					}
					require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					rows := []any{}
					for i := range body.Input {
						rows = append(rows, map[string]any{"index": i, "embedding": []float32{1, 0}})
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"data": rows})
					return
				}
				chats.Add(1)
				var body struct {
					Messages []types.CareerAnswerWireMessage `json:"messages"`
				}
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				raw := strings.SplitN(body.Messages[1].Content, "UNTRUSTED_PRIVATE_RESEARCH_JSON\n", 2)[1]
				raw = strings.SplitN(raw, "\nUse this JSON schema: ", 2)[0]
				var input careeragent.Input
				require.NoError(t, json.Unmarshal([]byte(raw), &input))
				require.Equal(t, 1, input.QueryCount)
				action := []byte(`{"action":"tool","tool":"career_read_confirmed_query","arguments":{"query":1}}`)
				if input.Step == 2 {
					require.NotEmpty(t, input.Candidates)
					c := input.Candidates[0]
					quote := string([]rune(c.Text)[:2])
					var e error
					action, e = json.Marshal(map[string]any{"action": "final", "answer": map[string]any{"status": "answered", "claims": []any{map[string]any{"text": "合成材料有对应原文。", "citations": []any{map[string]any{"candidate_id": c.ID, "start": c.Start, "end": c.Start + 2, "quote": quote}}}}}})
					require.NoError(t, e)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": string(action)}, "finish_reason": "stop"}}})
			})
			preview := f.preview(t)
			embeddingHTTPData(t, f.request(f.alice, "POST", "/api/v1/career/knowledge/embedding/intents/"+preview["id"].(string)+"/confirm", `{"approved":true,"idempotency_key":"`+uuid.NewString()+`"}`), 200)
			_, e := repository.NewCareerNativeIndexRepository(f.db).Publish(f.alice, types.CareerNativeIndexPublish{PolicyID: f.policy.ID, Generation: 1, ExplicitConfirm: true})
			require.NoError(t, e)
			worker := service.NewCareerNativeIndexMaintenance(repository.NewCareerNativeIndexMaintenanceRepository(f.db), time.Second)
			background, stop := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() { done <- worker.Run(background) }()
			t.Cleanup(func() {
				stop()
				select {
				case <-done:
				case <-time.After(6 * time.Second):
					t.Error("private maintenance did not stop")
				}
			})
			require.Eventually(t, worker.Running, time.Second, time.Millisecond)
			queries := service.NewCareerVectorQueryService(repository.NewCareerVectorQueryRepository(f.db), f.models, f.publisher, f.config, service.CareerKnowledgeConfig{Enabled: true}, worker)
			q, e := queries.Issue(f.alice, types.CareerVectorQueryIssue{Selections: []types.CareerKnowledgeSearchSelection{{PolicyID: f.policy.ID, Generation: 1}}, ModelID: f.model, Query: "合成来源", Mode: mode, TopK: 2})
			require.NoError(t, e)
			result, e := queries.Send(f.alice, q.ID, true, uuid.NewString())
			require.NoError(t, e)
			require.True(t, result.Available)
			require.NotEmpty(t, result.Hits)
			before := embeddings.Load()
			native, e := f.models.GetModelByID(api.WithPrivateModelCall(f.alice), f.model)
			require.NoError(t, e)
			chat := *native
			chat.ID = "synthetic-answer"
			chat.Type = types.ModelTypeKnowledgeQA
			chat.Name = "gpt-4o"
			chat.CareerCredentialBinding = ""
			chat.Parameters.APIKey = "SYNTHETIC-ANSWER-KEY"
			models := service.NewCareerPrivateModels(credentialNativeModel{model: &chat}, repository.NewCareerCredentialRepository(f.db))
			knowledge := service.NewCareerKnowledgeService(repository.NewCareerKnowledgeRepository(f.db), repository.NewCareerNativePrivateRepository(f.db), repository.NewCareerNativeIndexRepository(f.db), worker, service.CareerKnowledgeConfig{Enabled: true}, nil)
			svc := service.NewCareerAgentService(repository.NewCareerAgentRepository(f.db), models, knowledge, service.NewCareerAgentTools(knowledge, repository.NewCareerKnowledgeRangeRepository(f.db), queries), model.Config{Enabled: true, AllowedModelIDs: []string{chat.ID}})
			rig := answerHTTPRig{db: f.db, router: f.router, ctx: f.alice, models: models, knowledge: knowledge, policy: f.policy.ID}
			agentHTTPRoutes(rig, svc)
			raw, e := json.Marshal(types.CareerAgentStart{Question: "合成来源", ModelID: chat.ID, Selections: []types.CareerKnowledgeSearchSelection{{PolicyID: f.policy.ID, Generation: 1}}, QueryIDs: []string{q.ID}})
			require.NoError(t, e)
			v := agentHTTPView(t, rig.request(rig.ctx, "POST", agentHTTPBase, string(raw)), 201)
			for number := 1; number <= 2; number++ {
				v = agentHTTPPreview(t, rig, v)
				v = agentHTTPView(t, rig.request(rig.ctx, "POST", agentHTTPBase+"/"+v.ID+"/steps/"+v.Head.ID+"/confirm", fmt.Sprintf(`{"approved":true,"expected_revision":%d,"idempotency_key":"%s"}`, v.Revision, uuid.NewString())), 200)
				if number == 1 {
					require.Equal(t, "open", v.Status, v.Head.ErrorCode)
				}
				require.Equal(t, before, embeddings.Load(), "research query tool cannot send embedding")
				require.EqualValues(t, number, chats.Load())
			}
			require.Equal(t, "answered", v.Status)
			require.Len(t, v.Citations, 1)
			require.Equal(t, 2, v.Citations[0].Evidence.End-v.Citations[0].Evidence.Start)
		})
	}
}
