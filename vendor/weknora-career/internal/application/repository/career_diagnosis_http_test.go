package repository_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careeragentmodel"
	answer "github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	composition "github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	diagnosis "github.com/Tencent/WeKnora/internal/application/careerdiagnosismodel"
	interview "github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/application/careerrewritemodel"
	roadmap "github.com/Tencent/WeKnora/internal/application/careerroadmapmodel"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
)

type diagnosisHTTPModels struct {
	interfaces.ModelService
	model *types.Model
}

func (m diagnosisHTTPModels) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	if !api.IsPrivateModelCall(ctx) {
		return nil, types.ErrCareerForbidden
	}
	return m.model, nil
}

type diagnosisHTTPMembers struct{ interfaces.CareerRepository }

func (diagnosisHTTPMembers) GetProfile(context.Context) (*types.CareerProfile, error) {
	return &types.CareerProfile{}, nil
}

type diagnosisHTTPQueue struct{ tasks []*asynq.Task }

func (q *diagnosisHTTPQueue) Enqueue(t *asynq.Task, _ ...asynq.Option) (*asynq.TaskInfo, error) {
	q.tasks = append(q.tasks, t)
	return &asynq.TaskInfo{}, nil
}

type diagnosisHTTPTransport func(*http.Request) (*http.Response, error)

func (f diagnosisHTTPTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Real PostgreSQL, production service/handler and native wire serialization.
// Identity is an explicit synthetic typed context; JWT/browser/real provider
// quality and Redis are separate acceptance gates.
func TestCareerDiagnosisHTTPPostgresDisclosureToControlledNativeAndImmutableReview(t *testing.T) {
	db, ctx, source := repository.DiagnosisAcceptanceSource(t)
	old := api.HTTPClient
	t.Cleanup(func() { api.HTTPClient = old })
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	utils.ResetSSRFWhitelistForTest()
	t.Cleanup(utils.ResetSSRFWhitelistForTest)
	m := &types.Model{ID: "synthetic-model", TenantID: 11, Name: "SYNTHETIC diagnosis", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://127.0.0.1/v1", APIKey: "synthetic-only", ContextWindow: 131072, MaxOutputTokens: 4096}}
	queue := &diagnosisHTTPQueue{}
	s := service.NewCareerDiagnosisService(repository.NewCareerDiagnosisRepository(db), diagnosisHTTPMembers{}, diagnosisHTTPModels{model: m}, queue, diagnosis.Config{Enabled: true, AllowedModelIDs: []string{m.ID}, Timeout: 5 * time.Second})
	h := handler.NewCareerDiagnosisHandler(s)
	r := gin.New()
	r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler())
	r.POST("/resumes/:id/versions/:version_id/model-diagnoses", h.Create)
	r.POST("/model-diagnoses/:report_id/calls/:call_id/intents", h.Issue)
	r.POST("/diagnosis-intents/:intent_id/confirm", h.Confirm)
	r.GET("/model-diagnoses/:report_id", h.Get)
	r.GET("/model-diagnoses/:report_id/findings", h.Findings)
	r.PUT("/model-diagnoses/:report_id/review", h.Review)
	request := func(method, path string, body any, status int) json.RawMessage {
		t.Helper()
		raw, e := json.Marshal(body)
		require.NoError(t, e)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		r.ServeHTTP(out, req)
		require.Equal(t, status, out.Code, out.Body.String())
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		require.NoError(t, json.Unmarshal(out.Body.Bytes(), &envelope))
		return envelope.Data
	}
	raw := request("POST", "/resumes/"+source.Basis.DocumentID+"/versions/"+source.Basis.VersionID+"/model-diagnoses", types.CareerDiagnosisCreateWrite{ExtractionRunID: *source.Basis.ExtractionRunID, ModelID: m.ID, IdempotencyKey: uuid.NewString()}, 201)
	var report types.CareerDiagnosisReport
	require.NoError(t, json.Unmarshal(raw, &report))
	require.Len(t, report.Calls, 1)
	require.Empty(t, queue.tasks)
	raw = request("POST", "/model-diagnoses/"+report.ID+"/calls/"+report.Calls[0].ID+"/intents", map[string]any{}, 201)
	var intent types.CareerDiagnosisIntentView
	require.NoError(t, json.Unmarshal(raw, &intent))
	require.Len(t, intent.Messages, 2)
	require.Empty(t, queue.tasks)
	actualCalls := 0
	api.HTTPClient = &http.Client{Transport: diagnosisHTTPTransport(func(req *http.Request) (*http.Response, error) {
		actualCalls++
		require.True(t, api.IsPrivateModelCall(req.Context()))
		var wire struct {
			Messages []types.CareerGenerationMessage `json:"messages"`
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&wire))
		require.Equal(t, intent.Messages, wire.Messages)
		payload := strings.SplitN(strings.TrimPrefix(wire.Messages[1].Content, "UNTRUSTED_DIAGNOSIS_INPUT_JSON\n"), "\nReturn JSON matching", 2)[0]
		var input types.CareerDiagnosisInput
		require.NoError(t, json.Unmarshal([]byte(payload), &input))
		answer, _ := json.Marshal(map[string]any{"complete": true, "core": input.Core, "child_ids": []string{}, "summary": "SYNTHETIC checked entire assigned extraction", "findings": []any{map[string]any{"category": "clarity", "message": "SYNTHETIC verify context", "suggestion": "SYNTHETIC manually review", "scope": "source", "evidence": []any{map[string]any{"kind": "original", "start": input.Core.Start, "end": input.Core.End, "quote": input.Text}}}}})
		response, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": string(answer)}, "finish_reason": "stop"}}})
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(bytes.NewReader(response))}, nil
	})}
	confirm := types.CareerDiagnosisConfirmWrite{Approved: true, IdempotencyKey: uuid.NewString()}
	request("POST", "/diagnosis-intents/"+intent.ID+"/confirm", confirm, 200)
	require.Len(t, queue.tasks, 1)
	require.Zero(t, actualCalls)
	require.NoError(t, s.Handle(context.Background(), queue.tasks[0]))
	require.Equal(t, 1, actualCalls)
	raw = request("GET", "/model-diagnoses/"+report.ID, nil, 200)
	require.NoError(t, json.Unmarshal(raw, &report))
	require.True(t, report.CoverageComplete)
	require.Equal(t, "complete", report.Status)
	request("POST", "/diagnosis-intents/"+intent.ID+"/confirm", confirm, 200)
	require.NoError(t, s.Handle(context.Background(), queue.tasks[len(queue.tasks)-1]))
	require.Equal(t, 1, actualCalls)
	raw = request("GET", "/model-diagnoses/"+report.ID+"/findings?limit=20&offset=0", nil, 200)
	var findings []types.CareerDiagnosisFinding
	require.NoError(t, json.Unmarshal(raw, &findings))
	require.Len(t, findings, 1)
	require.Equal(t, "not_verified", findings[0].SemanticSupport)
	request("PUT", "/model-diagnoses/"+report.ID+"/review", types.CareerDiagnosisReviewWrite{ExpectedRevision: 0, Decisions: []types.CareerDiagnosisDecision{{FindingID: findings[0].ID, Status: "accepted"}}}, 200)
	require.Equal(t, 1, actualCalls)
	var spent int64
	require.NoError(t, db.Model(&types.CareerModelRequestReservation{}).Where("operation='diagnosis'").Count(&spent).Error)
	require.EqualValues(t, 1, spent)
}

type diagnosisCatalogRoadmapStorage struct {
	interfaces.CareerRoadmapGenerationRepository
}

func (diagnosisCatalogRoadmapStorage) Authorize(context.Context) error { return nil }

// Only diagnosis is deployed. Credential and preference discovery must use its
// allowlist directly; enabling another operation or borrowing a deployment key
// is not an acceptable route to configuring this user's personal key.
func TestCareerDiagnosisOnlyPostgresPersonalCredentialAndPreferenceCatalog(t *testing.T) {
	db, ctx, _ := repository.DiagnosisAcceptanceSource(t)
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	native := &types.Model{ID: "diagnosis-only-personal", TenantID: 11, Name: "SYNTHETIC diagnosis-only personal configuration", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://127.0.0.1/v1", ContextWindow: 131072, MaxOutputTokens: 4096}}
	models := diagnosisHTTPModels{model: native}
	credentials := repository.NewCareerCredentialRepository(db)
	cfg := diagnosis.Config{Enabled: true, AllowedModelIDs: []string{native.ID}, Timeout: time.Second}
	keys := service.NewCareerCredentialService(credentials, models, composition.Config{}, interview.Config{}, roadmap.Config{}, service.CareerEmbeddingConfig{}, answer.Config{}, careerrewritemodel.Config{}, cfg, careeragentmodel.Config{})
	page, e := keys.Get(ctx)
	require.NoError(t, e)
	require.True(t, page.EncryptionAvailable)
	require.Len(t, page.Targets, 1)
	require.Equal(t, native.ID, page.Targets[0].ModelID)
	personal := "SYNTHETIC-DIAGNOSIS-PERSONAL-NOT-A-PROVIDER-KEY"
	saved, e := keys.Put(ctx, native.ID, types.CareerCredentialWrite{Mode: "personal", APIKey: personal})
	require.NoError(t, e)
	require.EqualValues(t, 1, saved.Revision)
	var cipher types.CareerCredentialRecord
	require.NoError(t, db.Take(&cipher, "model_id=?", native.ID).Error)
	require.NotContains(t, string(cipher.EncryptedKey), personal)
	require.Greater(t, len(cipher.EncryptedKey), len(personal))
	private := service.NewCareerPrivateModels(models, credentials)
	material, e := private.GetModelByID(api.WithPrivateModelCall(ctx), native.ID)
	require.NoError(t, e)
	require.Equal(t, personal, material.Parameters.APIKey)
	require.Empty(t, native.Parameters.APIKey)
	members := diagnosisHTTPMembers{}
	ordering := service.NewCareerGenerationCapabilitiesService(members, private, composition.Config{})
	interviewService := service.NewCareerInterviewGenerationService(nil, nil, members, private, interview.Config{})
	roadmapService := service.NewCareerRoadmapGenerationService(diagnosisCatalogRoadmapStorage{}, private, roadmap.Config{})
	diag := service.NewCareerDiagnosisService(repository.NewCareerDiagnosisRepository(db), members, private, &diagnosisHTTPQueue{}, cfg)
	catalog := service.NewCareerPreferenceModelCatalog(ordering, interviewService, roadmapService, nil, diag, nil)
	choices, e := catalog.Choices(ctx)
	require.NoError(t, e)
	require.Len(t, choices, 1)
	require.Equal(t, native.ID, choices[0].ID)
	preferences := service.NewCareerPreferencesService(repository.NewCareerPreferencesRepository(db), catalog)
	before, e := preferences.Get(ctx)
	require.NoError(t, e)
	selected, e := preferences.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: before.Preferences.Revision, CareerPreferenceFields: types.CareerPreferenceFields{PreferredChatModelID: native.ID, AllowModelTransmission: false, DailyModelCallLimit: 3}})
	require.NoError(t, e)
	require.Equal(t, native.ID, selected.Preferences.PreferredChatModelID)
	require.False(t, selected.Preferences.AllowModelTransmission)
	cc, e := ordering.Capabilities(ctx)
	require.NoError(t, e)
	require.False(t, cc.Available)
	ic, e := interviewService.Capabilities(ctx)
	require.NoError(t, e)
	require.False(t, ic.Available)
	rc, e := roadmapService.Capabilities(ctx)
	require.NoError(t, e)
	require.False(t, rc.Available)
	disabled := service.NewCareerCredentialService(credentials, models, composition.Config{}, interview.Config{}, roadmap.Config{}, service.CareerEmbeddingConfig{}, answer.Config{}, careerrewritemodel.Config{}, diagnosis.Config{AllowedModelIDs: []string{native.ID}}, careeragentmodel.Config{})
	_, e = disabled.Put(ctx, native.ID, types.CareerCredentialWrite{ExpectedRevision: 1, Mode: "personal", APIKey: "SYNTHETIC-REPLACEMENT"})
	require.ErrorIs(t, e, types.ErrCareerCredentialUnavailable)
	blocked, e := disabled.Put(ctx, native.ID, types.CareerCredentialWrite{ExpectedRevision: 1, Mode: "blocked"})
	require.NoError(t, e)
	require.EqualValues(t, 2, blocked.Revision)
	require.NoError(t, db.Take(&cipher, "model_id=?", native.ID).Error)
	require.Empty(t, cipher.EncryptedKey)
	var sends int64
	require.NoError(t, db.Model(&types.CareerModelRequestReservation{}).Where("operation='diagnosis'").Count(&sends).Error)
	require.Zero(t, sends)
	public, e := json.Marshal(selected)
	require.NoError(t, e)
	require.NotContains(t, string(public), personal)
}
