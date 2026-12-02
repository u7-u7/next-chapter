//go:build career_native_index

package repository_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careeragentmodel"
	answer "github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/application/careerdiagnosismodel"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/application/careerrewritemodel"
	"github.com/Tencent/WeKnora/internal/application/careerroadmapmodel"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type answerHTTPRig struct {
	db        *gorm.DB
	router    *gin.Engine
	ctx       context.Context
	policy    string
	service   *service.CareerAnswerService
	knowledge interfaces.CareerKnowledgeService
	models    *service.CareerPrivateModels
	keywords  types.CareerAnswerIssue
}

const answerHTTPBase = "/api/v1/career/knowledge/answers"
const nativeAnswerOutput = `{"status":"answered","claims":[{"text":"资料中出现 quasar。","citations":[{"candidate_id":"c1","start":3,"end":9,"quote":"quasar"}]}]}`

func answerDigest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
func newAnswerHTTPRig(t *testing.T, provider http.HandlerFunc) answerHTTPRig {
	t.Helper()
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	db := repository.NativeKnowledgeAcceptanceDB(t)
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	server := httptest.NewServer(provider)
	t.Cleanup(server.Close)
	native := credentialNativeModel{model: &types.Model{ID: "synthetic-answer", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive, Source: types.ModelSourceRemote, Parameters: types.ModelParameters{Provider: "openai", BaseURL: server.URL + "/v1", APIKey: "SYNTHETIC-ANSWER-KEY"}}}
	credentials := repository.NewCareerCredentialRepository(db)
	models := service.NewCareerPrivateModels(native, credentials)
	cfg := answer.Config{Enabled: true, AllowedModelIDs: []string{native.model.ID}, Timeout: 5 * time.Second}
	_, e := repository.NewCareerPreferencesRepository(db).Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: 0, CareerPreferenceFields: types.CareerPreferenceFields{AllowModelTransmission: true, DailyModelCallLimit: 3}})
	require.NoError(t, e)
	worker := service.NewCareerNativeIndexMaintenance(repository.NewCareerNativeIndexMaintenanceRepository(db), time.Second)
	background, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- worker.Run(background) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(6 * time.Second):
			t.Error("private maintenance did not stop")
		}
	})
	require.Eventually(t, worker.Running, time.Second, time.Millisecond)
	readiness := service.NewCareerAnswerReadiness(repository.NewCareerAnswerRepository(db), models, cfg)
	knowledge := service.NewCareerKnowledgeService(repository.NewCareerKnowledgeRepository(db), repository.NewCareerNativePrivateRepository(db), repository.NewCareerNativeIndexRepository(db), worker, service.CareerKnowledgeConfig{Enabled: true}, nil, readiness)
	text := "合成 quasar 未负责上线。😀é"
	doc, e := repository.NewCareerDocumentRepository(db).Write(ctx, types.CareerSourceWrite{Kind: "job", Title: "SYNTHETIC PRIVATE ANSWER", Company: "SYNTHETIC", SourceKind: "manual", MediaType: "text/plain; charset=utf-8", Content: []byte(text), SHA256: answerDigest(text), RequestKey: answerDigest(uuid.NewString()), Fingerprint: answerDigest(uuid.NewString())})
	require.NoError(t, e)
	p, e := knowledge.Publish(ctx, types.CareerKnowledgePublish{DocumentKind: "job", DocumentID: doc.Document.ID, VersionID: doc.Version.ID, ExplicitConfirm: true, IdempotencyKey: uuid.NewString()})
	require.NoError(t, e)
	svc := service.NewCareerAnswerService(repository.NewCareerAnswerRepository(db), models, knowledge, nil, cfg)
	h := handler.NewCareerAnswerHandler(svc)
	r := gin.New()
	r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler())
	r.GET(answerHTTPBase+"/capabilities", h.Capabilities)
	r.POST(answerHTTPBase, h.Issue)
	r.GET(answerHTTPBase, h.Recent)
	r.GET(answerHTTPBase+"/:answer_id", h.View)
	r.POST(answerHTTPBase+"/:answer_id/confirm", h.Send)
	r.POST(answerHTTPBase+"/:answer_id/cancel", h.Cancel)
	r.DELETE(answerHTTPBase+"/:answer_id", h.Delete)
	ch := handler.NewCareerCredentialHandler(service.NewCareerCredentialService(credentials, native, careercompositionmodel.Config{}, careerinterviewmodel.Config{}, careerroadmapmodel.Config{}, service.CareerEmbeddingConfig{}, cfg, careerrewritemodel.Config{}, careerdiagnosismodel.Config{}, careeragentmodel.Config{}))
	r.PUT("/api/v1/career/model-credentials/:model_id", ch.Put)
	return answerHTTPRig{db: db, router: r, ctx: ctx, policy: p.PolicyID, service: svc, knowledge: knowledge, models: models, keywords: types.CareerAnswerIssue{Question: "quasar", ModelID: native.model.ID, Mode: "keyword", QueryID: "", Selections: []types.CareerKnowledgeSearchSelection{{PolicyID: p.PolicyID, Generation: 1}}}}
}
func (f answerHTTPRig) request(ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
	out := httptest.NewRecorder()
	f.router.ServeHTTP(out, httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx))
	return out
}
func answerHTTPView(t *testing.T, out *httptest.ResponseRecorder, status int) *types.CareerAnswerView {
	t.Helper()
	require.Equal(t, status, out.Code, out.Body.String())
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	require.NotContains(t, out.Body.String(), "SYNTHETIC-ANSWER-KEY")
	if status != 200 && status != 201 {
		return nil
	}
	var envelope struct {
		Data types.CareerAnswerView `json:"data"`
	}
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &envelope))
	return &envelope.Data
}
func (f answerHTTPRig) issue(t *testing.T) *types.CareerAnswerView {
	t.Helper()
	raw, e := json.Marshal(f.keywords)
	require.NoError(t, e)
	return answerHTTPView(t, f.request(f.ctx, "POST", answerHTTPBase, string(raw)), 201)
}
func TestCareerAnswerHTTPNativeRetrievalConsentOneChatAndFreeHistory(t *testing.T) {
	var calls atomic.Int32
	sent := make(chan []types.CareerAnswerWireMessage, 1)
	f := newAnswerHTTPRig(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		require.Equal(t, "Bearer SYNTHETIC-ANSWER-KEY", r.Header.Get("Authorization"))
		var body struct {
			Messages []types.CareerAnswerWireMessage `json:"messages"`
			Stream   bool                            `json:"stream"`
			Tools    []any                           `json:"tools"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.False(t, body.Stream)
		require.Empty(t, body.Tools)
		sent <- body.Messages
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": nativeAnswerOutput}, "finish_reason": "stop"}}})
	})
	v := f.issue(t)
	require.Equal(t, "awaiting_consent", v.Status)
	require.Zero(t, calls.Load())
	path := answerHTTPBase + "/" + v.ID
	bob := types.WithPrincipal(f.ctx, types.Principal{Type: types.PrincipalWebUser, ID: "bob"})
	other := context.WithValue(f.ctx, types.TenantIDContextKey, uint64(12))
	answerHTTPView(t, f.request(bob, "GET", path, ""), 404)
	answerHTTPView(t, f.request(other, "GET", path, ""), 404)
	for _, body := range []string{`{"approved":false,"idempotency_key":"` + uuid.NewString() + `"}`, `{"approved":true,"owner":"bob","idempotency_key":"` + uuid.NewString() + `"}`, `{"approved":true,"approved":false,"idempotency_key":"` + uuid.NewString() + `"}`} {
		answerHTTPView(t, f.request(f.ctx, "POST", path+"/confirm", body), 422)
	}
	require.Zero(t, calls.Load())
	key := uuid.NewString()
	got := answerHTTPView(t, f.request(f.ctx, "POST", path+"/confirm", `{"approved":true,"idempotency_key":"`+key+`"}`), 200)
	require.Equal(t, "succeeded", got.Status)
	require.Equal(t, v.Messages, <-sent)
	require.EqualValues(t, 1, calls.Load())
	require.Len(t, got.Citations, 1)
	require.Equal(t, "quasar", got.Citations[0].Evidence.Quote)
	require.Equal(t, 3, got.Citations[0].Evidence.Start)
	answerHTTPView(t, f.request(f.ctx, "GET", path, ""), 200)
	answerHTTPView(t, f.request(f.ctx, "POST", path+"/confirm", `{"approved":true,"idempotency_key":"`+uuid.NewString()+`"}`), 200)
	require.EqualValues(t, 1, calls.Load())
	var n int64
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='answer'").Count(&n).Error)
	require.EqualValues(t, 1, n)
	_, e := repository.NewCareerNativePrivateRepository(f.db).TombstonePolicy(f.ctx, f.policy, 1)
	require.NoError(t, e)
	answerHTTPView(t, f.request(f.ctx, "GET", path, ""), 404)
	require.EqualValues(t, 1, calls.Load())
	require.NoError(t, f.db.Model(&types.CareerAnswerRecord{}).Count(&n).Error)
	require.Zero(t, n)
}
func TestCareerAnswerHTTPNativeLateRevocationCancelsAndCannotPersist(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	f := newAnswerHTTPRig(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		close(entered)
		select {
		case <-r.Context().Done():
		case <-release:
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": nativeAnswerOutput}, "finish_reason": "stop"}}})
	})
	v := f.issue(t)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- f.request(f.ctx, "POST", answerHTTPBase+"/"+v.ID+"/confirm", `{"approved":true,"idempotency_key":"`+uuid.NewString()+`"}`)
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("native Chat did not start")
	}
	_, e := repository.NewCareerNativePrivateRepository(f.db).TombstonePolicy(f.ctx, f.policy, 1)
	require.NoError(t, e)
	close(release)
	select {
	case out := <-done:
		answerHTTPView(t, out, 404)
	case <-time.After(5 * time.Second):
		t.Fatal("revoked answer did not stop")
	}
	require.EqualValues(t, 1, calls.Load())
	var n int64
	require.NoError(t, f.db.Model(&types.CareerAnswerRecord{}).Count(&n).Error)
	require.Zero(t, n)
}
func TestCareerAnswerHTTPNativeEmptyEvidenceLocalRefusalAndStrictInput(t *testing.T) {
	var calls atomic.Int32
	f := newAnswerHTTPRig(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(500) })
	for _, body := range []string{`{"owner":"bob"}`, `{"question":"x","model_id":"synthetic-answer","mode":"keyword","query_id":"","selections":null}`, `{"question":"x","model_id":"synthetic-answer","mode":"keyword","query_id":"","selections":[{"policy_id":"` + f.policy + `","generation":null}]}`} {
		answerHTTPView(t, f.request(f.ctx, "POST", answerHTTPBase, body), 422)
	}
	f.keywords.Question = "zzzzunmatchedsynthetic"
	v := f.issue(t)
	require.Equal(t, "no_evidence", v.Status)
	require.JSONEq(t, `{"status":"insufficient_evidence","claims":[]}`, string(v.Output))
	answerHTTPView(t, f.request(f.ctx, "POST", answerHTTPBase+"/"+v.ID+"/confirm", `{"approved":true,"idempotency_key":"`+uuid.NewString()+`"}`), 200)
	require.Zero(t, calls.Load())
	var n int64
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='answer'").Count(&n).Error)
	require.Zero(t, n)
}

func TestCareerAnswerHTTPNativeVectorAndHybridReuseConfirmedQuery(t *testing.T) {
	for _, mode := range []string{"vector", "hybrid"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			f := newEmbeddingHTTPRig(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if strings.HasSuffix(r.URL.Path, "/embeddings") {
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
				out := `{"status":"answered","claims":[{"text":"资料为合成来源。","citations":[{"candidate_id":"c1","start":0,"end":2,"quote":"合成"}]}]}`
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": out}, "finish_reason": "stop"}}})
			})
			preview := f.preview(t)
			embeddingHTTPData(t, f.request(f.alice, "POST", "/api/v1/career/knowledge/embedding/intents/"+preview["id"].(string)+"/confirm", `{"approved":true,"idempotency_key":"`+uuid.NewString()+`"}`), 200)
			_, e := repository.NewCareerNativeIndexRepository(f.db).Publish(f.alice, types.CareerNativeIndexPublish{PolicyID: f.policy.ID, Generation: 1, ExplicitConfirm: true})
			require.NoError(t, e)
			worker := service.NewCareerNativeIndexMaintenance(repository.NewCareerNativeIndexMaintenanceRepository(f.db), time.Second)
			bg, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() { done <- worker.Run(bg) }()
			t.Cleanup(func() {
				cancel()
				select {
				case <-done:
				case <-time.After(6 * time.Second):
					t.Error("maintenance did not stop")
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
			nativeModel, e := f.models.GetModelByID(api.WithPrivateModelCall(f.alice), f.model)
			require.NoError(t, e)
			chat := *nativeModel
			chat.ID = "synthetic-answer"
			chat.Type = types.ModelTypeKnowledgeQA
			chat.Name = "gpt-4o"
			chat.CareerCredentialBinding = ""
			chat.Parameters.APIKey = "SYNTHETIC-ANSWER-KEY"
			models := service.NewCareerPrivateModels(credentialNativeModel{model: &chat}, repository.NewCareerCredentialRepository(f.db))
			svc := service.NewCareerAnswerService(repository.NewCareerAnswerRepository(f.db), models, nil, queries, answer.Config{Enabled: true, AllowedModelIDs: []string{chat.ID}})
			base := calls.Load()
			knowledge := service.NewCareerKnowledgeService(repository.NewCareerKnowledgeRepository(f.db), repository.NewCareerNativePrivateRepository(f.db), repository.NewCareerNativeIndexRepository(f.db), worker, service.CareerKnowledgeConfig{Enabled: true}, nil)
			toolset, e := service.NewCareerAgentTools(knowledge, repository.NewCareerKnowledgeRangeRepository(f.db), queries).Bind(f.alice, []types.CareerKnowledgeSearchSelection{{PolicyID: f.policy.ID, Generation: 1}}, []string{q.ID})
			require.NoError(t, e)
			observation, e := toolset.Execute(f.alice, service.CareerAgentQueryTool, json.RawMessage(`{"query":1}`))
			require.NoError(t, e)
			require.Contains(t, observation.Output, "source")
			require.Equal(t, base, calls.Load(), "confirmed-query tool must not resend embedding")
			in := types.CareerAnswerIssue{Question: q.Query, ModelID: chat.ID, Mode: mode, QueryID: q.ID, Selections: []types.CareerKnowledgeSearchSelection{}}
			v, e := svc.Issue(f.alice, in)
			require.NoError(t, e)
			require.Equal(t, base, calls.Load())
			_, e = svc.Issue(f.bob, in)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			wrong := in
			wrong.Question = "different query"
			_, e = svc.Issue(f.alice, wrong)
			require.ErrorIs(t, e, types.ErrCareerConflict)
			got, e := svc.Send(f.alice, v.ID, true, uuid.NewString())
			require.NoError(t, e)
			require.Equal(t, "succeeded", got.Status)
			require.Len(t, got.Citations, 1)
			require.Equal(t, "合成", got.Citations[0].Evidence.Quote)
			require.Equal(t, base+1, calls.Load())
			_, e = svc.View(f.alice, v.ID)
			require.NoError(t, e)
			require.Equal(t, base+1, calls.Load())
		})
	}
}

func TestCareerAnswerHTTPNativeCredentialBlockBeforeAndAfterAdmission(t *testing.T) {
	for _, when := range []string{"before", "during"} {
		t.Run(when, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			var calls atomic.Int32
			f := newAnswerHTTPRig(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				close(entered)
				select {
				case <-release:
				case <-r.Context().Done():
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": nativeAnswerOutput}, "finish_reason": "stop"}}})
			})
			v := f.issue(t)
			path := answerHTTPBase + "/" + v.ID + "/confirm"
			body := `{"approved":true,"idempotency_key":"` + uuid.NewString() + `"}`
			block := func() {
				out := f.request(f.ctx, "PUT", "/api/v1/career/model-credentials/synthetic-answer", `{"expected_revision":0,"mode":"blocked","api_key":""}`)
				require.Equal(t, 200, out.Code, out.Body.String())
				require.NotContains(t, out.Body.String(), "SYNTHETIC-ANSWER-KEY")
			}
			if when == "before" {
				block()
				answerHTTPView(t, f.request(f.ctx, "POST", path, body), 503)
				require.Zero(t, calls.Load())
				return
			}
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() { done <- f.request(f.ctx, "POST", path, body) }()
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("native Chat did not start")
			}
			block()
			close(release)
			select {
			case out := <-done:
				got := answerHTTPView(t, out, 200)
				require.Equal(t, "unknown", got.Status)
				require.JSONEq(t, "null", string(got.Output))
				require.True(t, got.DeliveryMayHaveOccurred)
			case <-time.After(5 * time.Second):
				t.Fatal("credential change did not stop answer")
			}
			require.EqualValues(t, 1, calls.Load())
			var n int64
			require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='answer'").Count(&n).Error)
			require.EqualValues(t, 1, n)
		})
	}
}
