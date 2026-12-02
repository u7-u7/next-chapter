//go:build career_native_index

package repository_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/application/careeragentmodel"
	"github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/application/careerdiagnosismodel"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/application/careerrewritemodel"
	"github.com/Tencent/WeKnora/internal/application/careerroadmapmodel"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/hibiken/asynq"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type embeddingHTTPRig struct {
	db         *gorm.DB
	policy     *types.CareerNativePolicy
	router     *gin.Engine
	alice, bob context.Context
	model      string
	models     *service.CareerPrivateModels
	publisher  interfaces.CareerEmbeddingService
	config     service.CareerEmbeddingConfig
}

func newEmbeddingHTTPRig(t *testing.T, provider http.HandlerFunc, wrappers ...func(interfaces.CareerEmbeddingRepository) interfaces.CareerEmbeddingRepository) embeddingHTTPRig {
	t.Helper()
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	db, p := repository.NativeEmbeddingAcceptanceFixture(t)
	server := httptest.NewServer(provider)
	t.Cleanup(server.Close)
	native := credentialNativeModel{model: &types.Model{ID: "synthetic-embedding", TenantID: 11, Name: "text-embedding-3-small", Type: types.ModelTypeEmbedding, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: server.URL + "/v1", APIKey: "SYNTHETIC-DEPLOYMENT-EMBEDDING", EmbeddingParameters: types.EmbeddingParameters{Dimension: 2, SupportsDimensionOverride: true}}}}
	repo := repository.NewCareerCredentialRepository(db)
	cfg := service.CareerEmbeddingConfig{Enabled: true, AllowedModelIDs: []string{native.model.ID}, Timeout: 5 * time.Second}
	credentials := handler.NewCareerCredentialHandler(service.NewCareerCredentialService(repo, native, careercompositionmodel.Config{}, careerinterviewmodel.Config{}, careerroadmapmodel.Config{}, cfg, careeranswermodel.Config{}, careerrewritemodel.Config{}, careerdiagnosismodel.Config{}, careeragentmodel.Config{}))
	models := service.NewCareerPrivateModels(native, repo)
	embeddings := repository.NewCareerEmbeddingRepository(db)
	for _, wrap := range wrappers {
		embeddings = wrap(embeddings)
	}
	publisher := service.NewCareerEmbeddingService(embeddings, models, cfg)
	h := handler.NewCareerEmbeddingHandler(publisher)
	r := gin.New()
	r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler())
	r.GET("/api/v1/career/model-credentials", credentials.Get)
	r.PUT("/api/v1/career/model-credentials/:model_id", credentials.Put)
	base := "/api/v1/career/knowledge/embedding"
	r.GET(base+"/capabilities", h.Capabilities)
	r.POST(base+"/intents", h.Issue)
	r.GET(base+"/intents/:intent_id", h.Intent)
	r.POST(base+"/intents/:intent_id/confirm", h.Send)
	r.GET(base+"/runs/:run_id", h.Run)
	ctx := func(user string) context.Context {
		return types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: user})
	}
	return embeddingHTTPRig{db: db, policy: p, router: r, alice: ctx("alice"), bob: ctx("bob"), model: native.model.ID, models: models, publisher: publisher, config: cfg}
}
func (f embeddingHTTPRig) request(who context.Context, method, path, body string) *httptest.ResponseRecorder {
	out := httptest.NewRecorder()
	f.router.ServeHTTP(out, httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(who))
	return out
}
func embeddingHTTPData(t *testing.T, out *httptest.ResponseRecorder, status int) map[string]any {
	t.Helper()
	require.Equal(t, status, out.Code, out.Body.String())
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	var response map[string]any
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &response))
	require.NotContains(t, out.Body.String(), "SYNTHETIC-OWNER-EMBEDDING-KEY")
	if status != 200 && status != 201 {
		return nil
	}
	return response["data"].(map[string]any)
}
func (f embeddingHTTPRig) preview(t *testing.T) map[string]any {
	t.Helper()
	key := `{"expected_revision":0,"mode":"personal","api_key":"SYNTHETIC-OWNER-EMBEDDING-KEY"}`
	embeddingHTTPData(t, f.request(f.alice, "PUT", "/api/v1/career/model-credentials/"+f.model, key), 200)
	return embeddingHTTPData(t, f.request(f.alice, "POST", "/api/v1/career/knowledge/embedding/intents", `{"policy_id":"`+f.policy.ID+`","generation":1,"model_id":"`+f.model+`","offset":0}`), 201)
}
func TestCareerEmbeddingHTTPPrivateKeyConsentAndNativeVectors(t *testing.T) {
	var calls atomic.Int32
	var sent []string
	f := newEmbeddingHTTPRig(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		require.Equal(t, "/v1/embeddings", r.URL.Path)
		require.Equal(t, "Bearer SYNTHETIC-OWNER-EMBEDDING-KEY", r.Header.Get("Authorization"))
		var body struct {
			Input []string `json:"input"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		sent = body.Input
		rows := []any{}
		for i := len(body.Input) - 1; i >= 0; i-- {
			rows = append(rows, map[string]any{"index": i, "embedding": []float32{float32(i + 1), 2}})
		}
		require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"data": rows}))
	})
	meta := embeddingHTTPData(t, f.request(f.alice, "GET", "/api/v1/career/model-credentials", ""), 200)
	require.Equal(t, "Embedding", meta["targets"].([]any)[0].(map[string]any)["model_type"])
	preview := f.preview(t)
	require.Zero(t, calls.Load())
	require.False(t, preview["consumed"].(bool))
	var expected []string
	for _, x := range preview["exact_payload"].([]any) {
		expected = append(expected, x.(map[string]any)["text"].(string))
	}
	path := "/api/v1/career/knowledge/embedding/intents/" + preview["id"].(string)
	embeddingHTTPData(t, f.request(f.bob, "GET", path, ""), 404)
	embeddingHTTPData(t, f.request(f.alice, "POST", path+"/confirm", `{"approved":true,"idempotency_key":"`+uuid.NewString()+`","vectors":[]}`), 422)
	embeddingHTTPData(t, f.request(f.alice, "POST", path+"/confirm", `{"approved":false,"idempotency_key":"`+uuid.NewString()+`"}`), 422)
	require.Zero(t, calls.Load())
	confirm := `{"approved":true,"idempotency_key":"` + uuid.NewString() + `"}`
	run := embeddingHTTPData(t, f.request(f.alice, "POST", path+"/confirm", confirm), 200)
	require.Equal(t, "succeeded", run["status"])
	require.True(t, run["source_complete"].(bool))
	require.Equal(t, expected, sent)
	embeddingHTTPData(t, f.request(f.alice, "POST", path+"/confirm", confirm), 200)
	require.EqualValues(t, 1, calls.Load())
	var count int64
	require.NoError(t, f.db.Table("career_model_request_reservations").Where("operation='embedding'").Count(&count).Error)
	require.EqualValues(t, 1, count)
	var ok bool
	require.NoError(t, f.db.Raw(`SELECT bool_and(public.vector_dims(embedding)=2 AND embedding::text='['||(span_start/448+1)::text||',2]') FROM career_private.embedding_vectors`).Scan(&ok).Error)
	require.True(t, ok, "native vectors retain their original source/index correspondence")
	_, e := repository.NewCareerNativePrivateRepository(f.db).TombstonePolicy(f.alice, f.policy.ID, 1)
	require.NoError(t, e)
	embeddingHTTPData(t, f.request(f.alice, "GET", path, ""), 404)
	require.NoError(t, f.db.Table("career_private.embedding_vectors").Count(&count).Error)
	require.Zero(t, count)
}
func TestCareerEmbeddingHTTPLateCredentialChangeDropsVectors(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	f := newEmbeddingHTTPRig(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct {
			Input []string `json:"input"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		close(started)
		<-release
		rows := []any{}
		for i := range body.Input {
			rows = append(rows, map[string]any{"index": i, "embedding": []float32{1, 2}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rows})
	})
	preview := f.preview(t)
	path := "/api/v1/career/knowledge/embedding/intents/" + preview["id"].(string) + "/confirm"
	confirm := `{"approved":true,"idempotency_key":"` + uuid.NewString() + `"}`
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- f.request(f.alice, "POST", path, confirm) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("controlled provider was not called")
	}
	embeddingHTTPData(t, f.request(f.alice, "PUT", "/api/v1/career/model-credentials/"+f.model, `{"expected_revision":1,"mode":"blocked","api_key":""}`), 200)
	close(release)
	var result *httptest.ResponseRecorder
	select {
	case result = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("late response did not finish")
	}
	run := embeddingHTTPData(t, result, 200)
	require.Equal(t, "unknown", run["status"])
	require.Equal(t, "configuration_changed", run["error_code"])
	embeddingHTTPData(t, f.request(f.alice, "POST", path, confirm), 200)
	require.EqualValues(t, 1, calls.Load())
	var count int64
	require.NoError(t, f.db.Table("career_private.embedding_vectors").Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, f.db.Table("career_model_request_reservations").Where("operation='embedding'").Count(&count).Error)
	require.EqualValues(t, 1, count)
}

type embeddingBeforeConsume struct {
	interfaces.CareerEmbeddingRepository
	before func(context.Context) error
}

func (r embeddingBeforeConsume) Consume(ctx context.Context, id, digest, key string) (*types.CareerEmbeddingDispatch, error) {
	if e := r.before(ctx); e != nil {
		return nil, e
	}
	return r.CareerEmbeddingRepository.Consume(ctx, id, digest, key)
}
func TestCareerEmbeddingHTTPCredentialRotationBetweenLookupAndAdmission(t *testing.T) {
	var calls atomic.Int32
	var f embeddingHTTPRig
	f = newEmbeddingHTTPRig(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(500) }, func(repo interfaces.CareerEmbeddingRepository) interfaces.CareerEmbeddingRepository {
		return embeddingBeforeConsume{repo, func(ctx context.Context) error {
			_, e := repository.NewCareerCredentialRepository(f.db).Put(ctx, "synthetic-embedding", types.CareerCredentialWrite{ExpectedRevision: 1, Mode: "personal", APIKey: "SYNTHETIC-ROTATED-KEY"})
			return e
		}}
	})
	v := f.preview(t)
	path := "/api/v1/career/knowledge/embedding/intents/" + v["id"].(string)
	embeddingHTTPData(t, f.request(f.alice, "POST", path+"/confirm", `{"approved":true,"idempotency_key":"`+uuid.NewString()+`"}`), 409)
	require.Zero(t, calls.Load(), "rotation completed before admission cannot send the old frozen key")
	var n int64
	require.NoError(t, f.db.Table("career_model_request_reservations").Where("operation='embedding'").Count(&n).Error)
	require.Zero(t, n)
	current := embeddingHTTPData(t, f.request(f.alice, "GET", path, ""), 200)
	require.False(t, current["consumed"].(bool))
}

func TestCareerVectorQueryHTTPPreviewQueryOnlyAndFreeResultReplay(t *testing.T) {
	var calls atomic.Int32
	var last []string
	f := newEmbeddingHTTPRig(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct {
			Input []string `json:"input"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		last = append([]string(nil), body.Input...)
		rows := []any{}
		for i := range body.Input {
			rows = append(rows, map[string]any{"index": i, "embedding": []float32{1, 2}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rows})
	})
	preview := f.preview(t)
	embeddingHTTPData(t, f.request(f.alice, "POST", "/api/v1/career/knowledge/embedding/intents/"+preview["id"].(string)+"/confirm", `{"approved":true,"idempotency_key":"`+uuid.NewString()+`"}`), 200)
	baseline := calls.Load()
	q := handler.NewCareerVectorQueryHandler(service.NewCareerVectorQueryService(repository.NewCareerVectorQueryRepository(f.db), f.models, f.publisher, f.config, service.CareerKnowledgeConfig{}, nil))
	base := "/api/v1/career/knowledge/queries"
	f.router.POST(base, q.Issue)
	f.router.GET(base+"/:query_id", q.View)
	f.router.POST(base+"/:query_id/confirm", q.Send)
	f.router.GET(base+"/:query_id/results", q.Result)
	view := embeddingHTTPData(t, f.request(f.alice, "POST", base, `{"selections":[{"policy_id":"`+f.policy.ID+`","generation":1}],"model_id":"`+f.model+`","query":"合成查询仅此一段","mode":"vector","top_k":3}`), 201)
	require.Equal(t, baseline, calls.Load(), "preview sends nothing")
	path := base + "/" + view["id"].(string)
	embeddingHTTPData(t, f.request(f.bob, "GET", path, ""), 404)
	result := embeddingHTTPData(t, f.request(f.alice, "POST", path+"/confirm", `{"approved":true,"idempotency_key":"`+uuid.NewString()+`"}`), 200)
	require.True(t, result["available"].(bool))
	require.Equal(t, []string{"合成查询仅此一段"}, last, "source originals are not re-uploaded with a query")
	embeddingHTTPData(t, f.request(f.alice, "GET", path+"/results", ""), 200)
	embeddingHTTPData(t, f.request(f.alice, "POST", path+"/confirm", `{"approved":true,"idempotency_key":"`+uuid.NewString()+`"}`), 200)
	require.EqualValues(t, baseline+1, calls.Load(), "result reads and confirmations never send again")
	_, e := repository.NewCareerNativePrivateRepository(f.db).TombstonePolicy(f.alice, f.policy.ID, 1)
	require.NoError(t, e)
	embeddingHTTPData(t, f.request(f.alice, "GET", path+"/results", ""), 404)
}

type preferenceCatalog struct{}

type credentialNativeModel struct {
	interfaces.ModelService
	model *types.Model
}

func (m credentialNativeModel) GetModelByID(context.Context, string) (*types.Model, error) {
	return m.model, nil
}

type credentialTransport func(*http.Request) (*http.Response, error)

func (f credentialTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCareerCredentialsHTTPAndNativeFrozenTransport(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	db, generationInput, proposal := repository.NativeCredentialGenerationFixture(t)
	repo := repository.NewCareerCredentialRepository(db)
	native := credentialNativeModel{model: &types.Model{ID: "synthetic-key-model", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "http://127.0.0.1/v1", APIKey: "SYNTHETIC-DEPLOYMENT-KEY"}}}
	cfg := careercompositionmodel.Config{Enabled: true, AllowedModelIDs: []string{native.model.ID}}
	svc := service.NewCareerCredentialService(repo, native, cfg, careerinterviewmodel.Config{}, careerroadmapmodel.Config{}, service.CareerEmbeddingConfig{}, careeranswermodel.Config{}, careerrewritemodel.Config{}, careerdiagnosismodel.Config{}, careeragentmodel.Config{})
	h := handler.NewCareerCredentialHandler(svc)
	r := gin.New()
	r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler())
	r.GET("/api/v1/career/model-credentials", h.Get)
	r.PUT("/api/v1/career/model-credentials/:model_id", h.Put)
	ctx := func(tenant uint64, user string) context.Context {
		return types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, tenant), types.Principal{Type: types.PrincipalWebUser, ID: user})
	}
	alice, bob := ctx(11, "alice"), ctx(11, "bob")
	key := "SYNTHETIC-OWNER-KEY-NEVER-A-REAL-SECRET"
	request := func(who context.Context, method, path, body string, status int) map[string]any {
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(who))
		require.Equal(t, status, out.Code, out.Body.String())
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
		require.NotContains(t, out.Body.String(), key)
		require.NotContains(t, out.Body.String(), "SYNTHETIC-DEPLOYMENT-KEY")
		var v map[string]any
		require.NoError(t, json.Unmarshal(out.Body.Bytes(), &v))
		return v
	}
	base := "/api/v1/career/model-credentials"
	path := base + "/" + native.model.ID
	value := request(alice, "GET", base, "", 200)["data"].(map[string]any)
	require.Len(t, value["targets"], 1)
	body := `{"expected_revision":0,"mode":"personal","api_key":"` + key + `"}`
	request(alice, "PUT", path, body, 200)
	request(alice, "PUT", path, body, 409)
	request(alice, "GET", base, "", 200)
	wrapped := service.NewCareerPrivateModels(native, repo)
	selected, e := wrapped.GetModelByID(api.WithPrivateModelCall(alice), native.model.ID)
	require.NoError(t, e)
	require.Equal(t, key, selected.Parameters.APIKey)
	require.NotEmpty(t, selected.CareerCredentialBinding)
	other, e := wrapped.GetModelByID(api.WithPrivateModelCall(bob), native.model.ID)
	require.NoError(t, e)
	require.Equal(t, "SYNTHETIC-DEPLOYMENT-KEY", other.Parameters.APIKey)
	_, e = wrapped.GetModelByID(alice, native.model.ID)
	require.ErrorIs(t, e, types.ErrCareerCredentialUnavailable)
	first, e := careercompositionmodel.Select(alice, wrapped, cfg, native.model.ID)
	require.NoError(t, e)
	iv, e := careerinterviewmodel.Select(alice, wrapped, careerinterviewmodel.Config{Enabled: true, AllowedModelIDs: cfg.AllowedModelIDs}, native.model.ID)
	require.NoError(t, e)
	require.Equal(t, first.Digest, iv.Digest)
	rv, e := careerroadmapmodel.Select(alice, wrapped, careerroadmapmodel.Config{Enabled: true, AllowedModelIDs: cfg.AllowedModelIDs}, native.model.ID)
	require.NoError(t, e)
	require.Equal(t, first.Digest, rv.Digest)
	old := api.HTTPClient
	t.Cleanup(func() { api.HTTPClient = old })
	calls := 0
	api.HTTPClient = &http.Client{Transport: credentialTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		require.True(t, api.IsPrivateModelCall(req.Context()))
		require.Equal(t, "Bearer "+key, req.Header.Get("Authorization"))
		raw, e := io.ReadAll(req.Body)
		require.NoError(t, e)
		require.NotContains(t, string(raw), key)
		response, e := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": string(proposal)}, "finish_reason": "stop"}}})
		require.NoError(t, e)
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewBuffer(response)), Request: req}, nil
	})}
	frozen, e := careermodelsnapshot.Freeze(selected)
	require.NoError(t, e)
	digest, e := frozen.Digest()
	require.NoError(t, e)
	require.Equal(t, first.Digest, digest)
	generationInput.ModelID = native.model.ID
	generationInput.ModelDigest = first.Digest
	runs := repository.NewCareerGenerationRepository(db)
	run, e := runs.Create(alice, generationInput)
	require.NoError(t, e)
	payload, e := json.Marshal(map[string]string{"run_id": run.ID})
	require.NoError(t, e)
	worker := service.NewCareerGenerationWorker(runs, wrapped, nil, cfg)
	require.NoError(t, worker.Handle(context.Background(), asynq.NewTask(types.TypeCareerGeneration, payload)))
	saved, e := runs.Get(alice, run.ID)
	require.NoError(t, e)
	require.Equal(t, types.CareerGenerationSucceeded, saved.Status)
	require.True(t, saved.HasProposal)
	require.Equal(t, 1, calls)
	require.NoError(t, worker.Handle(context.Background(), asynq.NewTask(types.TypeCareerGeneration, payload)))
	require.Equal(t, 1, calls)
	usage, e := repository.NewCareerPreferencesRepository(db).Get(alice)
	require.NoError(t, e)
	require.Equal(t, 1, usage.Usage.ReservedRequests)
	// The same plaintext at a new revision must invalidate the old disclosure.
	request(alice, "PUT", path, strings.Replace(body, `"expected_revision":0`, `"expected_revision":1`, 1), 200)
	next, e := careercompositionmodel.Select(alice, wrapped, cfg, native.model.ID)
	require.NoError(t, e)
	require.NotEqual(t, first.Digest, next.Digest)
	// A deployment edit cannot carry a personal key to public plaintext HTTP or
	// hide a second credential in custom headers. Neither check sends a packet.
	originalBase := native.model.Parameters.BaseURL
	native.model.Parameters.BaseURL = "http://public.example/v1"
	_, e = wrapped.GetModelByID(api.WithPrivateModelCall(alice), native.model.ID)
	require.ErrorIs(t, e, types.ErrCareerCredentialUnavailable)
	unsafeTargets := request(alice, "GET", base, "", 200)["data"].(map[string]any)
	require.Empty(t, unsafeTargets["targets"])
	native.model.Parameters.BaseURL = originalBase
	native.model.Parameters.CustomHeaders = map[string]string{"Authorization": "SYNTHETIC-HEADER-KEY"}
	_, e = wrapped.GetModelByID(api.WithPrivateModelCall(alice), native.model.ID)
	require.ErrorIs(t, e, types.ErrCareerCredentialUnavailable)
	native.model.Parameters.CustomHeaders = nil
	require.Equal(t, 1, calls)
	request(alice, "PUT", path, `{"expected_revision":2,"mode":"blocked","api_key":""}`, 200)
	_, e = wrapped.GetModelByID(api.WithPrivateModelCall(alice), native.model.ID)
	require.ErrorIs(t, e, types.ErrCareerCredentialUnavailable)
	require.Equal(t, 1, calls)
	require.Equal(t, "SYNTHETIC-DEPLOYMENT-KEY", native.model.Parameters.APIKey)
	request(alice, "PUT", path, `{"expected_revision":3,"mode":"deployment","api_key":""}`, 200)
	restored, e := wrapped.GetModelByID(api.WithPrivateModelCall(alice), native.model.ID)
	require.NoError(t, e)
	require.Equal(t, "SYNTHETIC-DEPLOYMENT-KEY", restored.Parameters.APIKey)
	for _, bad := range []string{`{"expected_revision":4,"mode":"personal","api_key":null}`, `{"expected_revision":4,"mode":"personal","api_key":"x","api_key":"y"}`, `{"expected_revision":4,"mode":"personal","api_key":"x","owner":"bob"}`} {
		request(alice, "PUT", path, bad, 422)
	}
	foreign := request(ctx(12, "alice"), "GET", base, "", 200)["data"].(map[string]any)
	require.Empty(t, foreign["stored"])
	require.Empty(t, foreign["targets"])
}

func (preferenceCatalog) Choices(context.Context) ([]types.CareerPreferenceModelChoice, error) {
	return []types.CareerPreferenceModelChoice{{ID: "synthetic-allowed", Provider: "synthetic", ModelName: "synthetic only", Destination: "https://synthetic.invalid/v1"}}, nil
}

func TestCareerPreferencesHTTPPersistenceAndStrictShape(t *testing.T) {
	db := repository.NativeKnowledgeAcceptanceDB(t)
	h := handler.NewCareerPreferencesHandler(service.NewCareerPreferencesService(repository.NewCareerPreferencesRepository(db), preferenceCatalog{}))
	r := gin.New()
	r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler())
	r.GET("/api/v1/career/preferences", h.Get)
	r.PUT("/api/v1/career/preferences", h.Put)
	ctx := func(tenant uint64, user string) context.Context {
		return types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, tenant), types.Principal{Type: types.PrincipalWebUser, ID: user})
	}
	request := func(who context.Context, method, body string, status int) map[string]any {
		out := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/career/preferences", strings.NewReader(body)).WithContext(who)
		r.ServeHTTP(out, req)
		require.Equal(t, status, out.Code, out.Body.String())
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
		var result map[string]any
		require.NoError(t, json.Unmarshal(out.Body.Bytes(), &result))
		return result
	}
	alice := ctx(11, "alice")
	initial := request(alice, "GET", "", 200)["data"].(map[string]any)
	require.EqualValues(t, 0, initial["preferences"].(map[string]any)["revision"])
	body := `{"expected_revision":0,"preferred_chat_model_id":"synthetic-allowed","allow_model_transmission":false,"allow_interview_memory":false,"daily_model_call_limit":3}`
	value := request(alice, "PUT", body, 200)["data"].(map[string]any)
	require.EqualValues(t, 1, value["preferences"].(map[string]any)["revision"])
	request(alice, "PUT", body, 409)
	for _, who := range []context.Context{ctx(11, "bob"), ctx(12, "alice")} {
		v := request(who, "GET", "", 200)["data"].(map[string]any)
		require.EqualValues(t, 0, v["preferences"].(map[string]any)["revision"])
	}
	for _, invalid := range []string{strings.Replace(body, `"expected_revision":0`, `"expected_revision":1,"api_key":"SYNTHETIC-NOT-A-KEY"`, 1), strings.Replace(body, `"allow_model_transmission":false`, `"allow_model_transmission":null`, 1), strings.Replace(body, `"daily_model_call_limit":3`, `"daily_model_call_limit":3,"daily_model_call_limit":4`, 1), strings.Replace(body, `"synthetic-allowed"`, `"unapproved"`, 1)} {
		request(alice, "PUT", invalid, 422)
	}
}

// This test combines real handlers/services, native storage and the actual
// background loop. Identities are synthetic typed contexts; browser/JWT proof
// remains separate. The native-only export shares the isolated source fixture.
func TestCareerNativeKnowledgeHTTPAndBackgroundFlow(t *testing.T) {
	db := repository.NativeKnowledgeAcceptanceDB(t)
	policy := repository.NewCareerNativePrivateRepository(db)
	index := repository.NewCareerNativeIndexRepository(db)
	views := repository.NewCareerKnowledgeRepository(db)
	worker := service.NewCareerNativeIndexMaintenance(repository.NewCareerNativeIndexMaintenanceRepository(db), time.Second)
	background, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- worker.Run(background) }()
	stopped := false
	t.Cleanup(func() {
		if !stopped {
			cancel()
			select {
			case <-done:
			case <-time.After(6 * time.Second):
				t.Error("worker did not stop")
			}
		}
	})
	require.Eventually(t, worker.Running, time.Second, time.Millisecond)
	engine := func(enabled bool) *gin.Engine {
		h := handler.NewCareerKnowledgeHandler(service.NewCareerKnowledgeService(views, policy, index, worker, service.CareerKnowledgeConfig{Enabled: enabled}, nil))
		r := gin.New()
		r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler())
		r.GET("/api/v1/career/knowledge/capabilities", h.Capabilities)
		r.GET("/api/v1/career/knowledge/sources", h.Sources)
		r.POST("/api/v1/career/knowledge/sources", h.Publish)
		r.GET("/api/v1/career/knowledge/sources/:policy_id", h.Source)
		r.DELETE("/api/v1/career/knowledge/sources/:policy_id", h.Revoke)
		r.POST("/api/v1/career/knowledge/search", h.Search)
		return r
	}
	r := engine(true)
	off := engine(false)
	ctx := func(tenant uint64, user string) context.Context {
		return types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, tenant), types.Principal{Type: types.PrincipalWebUser, ID: user})
	}
	alice, bob, other := ctx(11, "alice"), ctx(11, "bob"), ctx(12, "alice")
	request := func(router *gin.Engine, who context.Context, method, path string, body any, status int) map[string]any {
		var raw []byte
		var e error
		if body != nil {
			raw, e = json.Marshal(body)
			require.NoError(t, e)
		}
		out := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/career/knowledge"+path, strings.NewReader(string(raw))).WithContext(who)
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(out, req)
		require.Equal(t, status, out.Code, out.Body.String())
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
		var result map[string]any
		require.NoError(t, json.Unmarshal(out.Body.Bytes(), &result))
		return result
	}
	digest := func(value string) string { h := sha256.Sum256([]byte(value)); return hex.EncodeToString(h[:]) }
	createJob := func(text string) *types.CareerDocumentMutation {
		d, e := repository.NewCareerDocumentRepository(db).Write(alice, types.CareerSourceWrite{Kind: "job", Title: "SYNTHETIC PRIVATE JOB", Company: "SYNTHETIC", SourceKind: "manual", MediaType: "text/plain; charset=utf-8", Content: []byte(text), SHA256: digest(text), RequestKey: digest(uuid.NewString()), Fingerprint: digest(uuid.NewString())})
		require.NoError(t, e)
		return d
	}
	cap := request(r, alice, "GET", "/capabilities", nil, 200)["data"].(map[string]any)
	require.Equal(t, true, cap["available"])
	require.Equal(t, false, cap["vector"])
	doc := createJob("合成 quasar 原文😀证据")
	input := types.CareerKnowledgePublish{DocumentKind: "job", DocumentID: doc.Document.ID, VersionID: doc.Version.ID, ExplicitConfirm: true, IdempotencyKey: uuid.NewString()}
	published := request(r, alice, "POST", "/sources", input, 201)["data"].(map[string]any)
	id := published["policy_id"].(string)
	require.Equal(t, "published", published["index_state"])
	require.Equal(t, "SYNTHETIC PRIVATE JOB", published["title"])
	replay := request(r, alice, "POST", "/sources", input, 201)["data"].(map[string]any)
	require.Equal(t, id, replay["policy_id"])
	for _, who := range []context.Context{bob, other} {
		request(r, who, "GET", "/sources/"+id, nil, 404)
		require.Empty(t, request(r, who, "GET", "/sources", nil, 200)["data"])
	}
	search := types.CareerKnowledgeSearch{Selections: []types.CareerKnowledgeSearchSelection{{PolicyID: id, Generation: 1}}, Query: "quasar", TopK: 5}
	hits := request(r, alice, "POST", "/search", search, 200)["data"].([]any)
	require.Len(t, hits, 1)
	require.Equal(t, "合成 quasar 原文😀证据", hits[0].(map[string]any)["evidence"].(map[string]any)["quote"])
	request(r, bob, "POST", "/search", search, 404)
	for _, body := range []any{map[string]any{"owner": "bob"}, map[string]any{"selections": []any{map[string]any{"policy_id": id, "generation": nil}}, "query": "quasar", "top_k": 1}} {
		request(r, alice, "POST", "/search", body, 422)
	}
	request(off, alice, "POST", "/search", search, 503)
	revoked := request(off, alice, "DELETE", "/sources/"+id+"?expected_generation=1", nil, 200)["data"].(map[string]any)
	require.Equal(t, "revoked", revoked["authority"])
	require.Nil(t, revoked["source"])
	require.Empty(t, revoked["title"])
	request(off, alice, "DELETE", "/sources/"+id+"?expected_generation=1", nil, 200)
	request(r, alice, "POST", "/search", search, 409)
	require.Eventually(t, func() bool { v, e := views.Source(alice, id); return e == nil && v.IndexState == "verified_online" }, 5*time.Second, 20*time.Millisecond)
	// New authorization after revocation is a new immutable policy, never an
	// old idempotency-key resurrection. Original deletion then reaches the worker.
	request(r, alice, "POST", "/sources", input, 404)
	input.IdempotencyKey = uuid.NewString()
	next := request(r, alice, "POST", "/sources", input, 201)["data"].(map[string]any)
	nextID := next["policy_id"].(string)
	require.NotEqual(t, id, nextID)
	require.NoError(t, repository.NewCareerDocumentRepository(db).Delete(alice, "job", doc.Document.ID, 1))
	require.Eventually(t, func() bool {
		v, e := views.Source(alice, nextID)
		return e == nil && v.IndexState == "verified_online" && v.Source == nil
	}, 5*time.Second, 20*time.Millisecond)
	doc2 := createJob("合成第二来源")
	input.DocumentID = doc2.Document.ID
	input.VersionID = doc2.Version.ID
	input.IdempotencyKey = uuid.NewString()
	current := request(r, alice, "POST", "/sources", input, 201)["data"].(map[string]any)
	currentID := current["policy_id"].(string)
	require.NoError(t, db.Exec("UPDATE tenant_members SET updated_at=updated_at+interval '1 second' WHERE tenant_id=11 AND user_id='alice'").Error)
	expired := request(r, alice, "GET", "/sources/"+currentID, nil, 200)["data"].(map[string]any)
	require.Equal(t, "expired", expired["authority"])
	require.Nil(t, expired["source"])
	require.Empty(t, expired["title"])
	request(r, alice, "GET", "/sources", nil, 200)
	request(off, alice, "DELETE", "/sources/"+currentID+"?expected_generation=1", nil, 200)
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
	stopped = true
	cap = request(r, alice, "GET", "/capabilities", nil, 200)["data"].(map[string]any)
	require.Equal(t, false, cap["available"])
	require.Equal(t, "maintenance_unavailable", cap["reason"])
}
