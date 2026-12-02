package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewworker"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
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

// Extends actual private native-parser/structure PostgreSQL fixtures. All model
// outputs below are synthetic protocol fixtures, never evidence of AI quality.
// No question is inserted by SQL or an HTTP trusted-write shortcut.
func exerciseInterviewGenerationHTTP(t *testing.T, db *gorm.DB, alice, bob context.Context, resume, job types.CareerStructure) func() {
	t.Helper()
	for _, migration := range []struct{ table, name string }{{"career_interview_sessions", "000146_career_interview_sessions.up.sql"}, {"career_interview_generation_intents", "000148_career_interview_generation.up.sql"}} {
		if !db.Migrator().HasTable(migration.table) {
			raw, e := os.ReadFile(filepath.Join("../../migrations/versioned", migration.name))
			require.NoError(t, e)
			require.NoError(t, db.Exec(string(raw)).Error)
		}
	}
	alice = types.WithCaller(alice, types.Caller{TenantID: 11, UserID: "alice", Role: types.TenantRoleOwner})
	bob = types.WithCaller(bob, types.Caller{TenantID: 11, UserID: "bob", Role: types.TenantRoleViewer})
	repo := repository.NewCareerInterviewGenerationRepository(db)
	sessions := repository.NewCareerInterviewRepository(db)
	model := &types.Model{ID: "synthetic-interview-model", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "http://127.0.0.1/v1", APIKey: "synthetic-interview-credential"}}
	models := integrationPrivateCredentials(t, db, alice, model)
	cfg := careerinterviewmodel.Config{Enabled: true, AllowedModelIDs: []string{model.ID}}
	members := repository.NewCareerRepository(db)
	makeRouter := func(c careerinterviewmodel.Config) *gin.Engine {
		r := gin.New()
		r.ContextWithFallback = true
		r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler(), middleware.NewAPIKeyRouteAuthorizer().Middleware())
		enabled := true
		guards := &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}}
		RegisterCareerInterviewRoutes(r.Group("/api/v1"), handler.NewCareerInterviewHandler(service.NewCareerInterviewService(sessions)), guards)
		generationService := service.NewCareerInterviewGenerationServiceWithReadiness(repo, sessions, members, models, c, func() bool { return true })
		RegisterCareerInterviewGenerationRoutes(r.Group("/api/v1"), handler.NewCareerInterviewGenerationHandler(generationService), guards)
		history, ok := generationService.(interfaces.CareerInterviewContextHistoryService)
		require.True(t, ok, "actual service must implement safe context history")
		RegisterCareerInterviewContextHistoryRoutes(r.Group("/api/v1"), handler.NewCareerInterviewContextHistoryHandler(history), guards)
		RegisterCareerMemoryRoutes(r.Group("/api/v1"), handler.NewCareerMemoryHandler(service.NewCareerMemoryService(repository.NewCareerMemoryRepository(db))), guards)
		RegisterCareerDeletionImpactRoutes(r.Group("/api/v1"), handler.NewCareerDeletionImpactHandler(service.NewCareerDeletionImpactService(repository.NewCareerDeletionImpactRepository(db))), guards)
		return r
	}
	r := makeRouter(cfg)
	disabled := makeRouter(careerinterviewmodel.Config{})
	encode := func(v any) string { b, e := json.Marshal(v); require.NoError(t, e); return string(b) }
	request := func(router *gin.Engine, ctx context.Context, method, path string, body any, status int) map[string]any {
		t.Helper()
		raw := ""
		if body != nil {
			raw = encode(body)
		}
		req := httptest.NewRequest(method, "/api/v1/career"+path, strings.NewReader(raw)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		require.Equal(t, status, out.Code, out.Body.String())
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
		require.NotContains(t, out.Body.String(), model.Parameters.APIKey)
		for _, field := range []string{"model_digest", "protocol_digest", "payload_digest", "lease_token", "request_key", "subject_id", "tenant_id"} {
			require.NotContains(t, out.Body.String(), `"`+field+`"`)
		}
		var v map[string]any
		require.NoError(t, json.Unmarshal(out.Body.Bytes(), &v))
		return v
	}
	decode := func(v any, target any) { require.NoError(t, json.Unmarshal([]byte(encode(v)), target)) }
	create := func() types.CareerInterviewView {
		var v types.CareerInterviewView
		decode(request(r, alice, "POST", "/interviews", types.CareerInterviewCreateWrite{Mode: "tech", ResumeStructureID: resume.ID, ResumeRevision: resume.Revision, JobStructureID: job.ID, JobRevision: job.Revision, IdempotencyKey: uuid.NewString()}, 201)["data"], &v)
		return v
	}
	view := create()
	sessionPath := "/interviews/" + view.Session.ID
	calls := 0
	var disclosed types.CareerInterviewInput
	var frozenDisclosure *types.CareerInterviewDisclosureSnapshot
	var syntheticOutput any
	uncertain := false
	old := api.HTTPClient
	t.Cleanup(func() { api.HTTPClient = old })
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	api.HTTPClient = &http.Client{Transport: generationIntegrationTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		require.True(t, api.IsPrivateModelCall(req.Context()))
		require.Equal(t, "Bearer SYNTHETIC-PRIVATE-INTEGRATION-KEY", req.Header.Get("Authorization"))
		require.Equal(t, "http", req.URL.Scheme)
		require.Equal(t, "127.0.0.1", req.URL.Host)
		require.Equal(t, "/v1/chat/completions", req.URL.Path)
		raw, e := io.ReadAll(req.Body)
		require.NoError(t, e)
		var wire struct {
			Messages []struct{ Role, Content string }
		}
		require.NoError(t, json.Unmarshal(raw, &wire))
		require.Len(t, wire.Messages, 2)
		require.Equal(t, "system", wire.Messages[0].Role)
		require.Equal(t, "user", wire.Messages[1].Role)
		if frozenDisclosure != nil {
			require.Equal(t, disclosed, frozenDisclosure.ModelInput)
			require.Len(t, frozenDisclosure.Messages, len(wire.Messages))
			for i, message := range wire.Messages {
				require.Equal(t, frozenDisclosure.Messages[i].Role, message.Role)
				require.Equal(t, frozenDisclosure.Messages[i].Content, message.Content, "full final wire, including format instructions, must equal immutable disclosure")
			}
		}
		prefix := "UNTRUSTED_INTERVIEW_DATA_JSON\n" + encode(disclosed)
		require.True(t, strings.HasPrefix(wire.Messages[1].Content, prefix+"\nUse this JSON schema: "), "actual user payload must equal exact server disclosure before fixed schema")
		var schema map[string]any
		require.NoError(t, json.Unmarshal([]byte(strings.TrimPrefix(wire.Messages[1].Content, prefix+"\nUse this JSON schema: ")), &schema))
		if uncertain {
			return nil, errors.New("synthetic transport delivery uncertain")
		}
		out := encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": encode(syntheticOutput)}, "finish_reason": "stop"}}})
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewBufferString(out)), Request: req}, nil
	})}
	worker := careerinterviewworker.New(repo, models, cfg)
	issue := func(id string, revision int64, op string) (types.CareerInterviewIntentView, types.CareerInterviewRunRecord, map[string]any) {
		t.Helper()
		body := types.CareerInterviewIntentWrite{ExpectedRevision: revision, Operation: op, ModelID: model.ID}
		path := "/interviews/" + id + "/generation-intents"
		request(r, bob, "POST", path, body, 404)
		var intent types.CareerInterviewIntentView
		decode(request(r, alice, "POST", path, body, 201)["data"], &intent)
		disclosed = intent.ModelInput
		require.Equal(t, "http://127.0.0.1", intent.Destination)
		require.Len(t, disclosed.Sources, 2)
		require.Equal(t, revision, disclosed.SessionRevision)
		for _, source := range disclosed.Sources {
			require.NotEmpty(t, source.Text)
		}
		ip := "/interview-generation-intents/" + intent.ID
		request(r, bob, "GET", ip, nil, 404)
		request(r, context.Background(), "GET", ip, nil, 401)
		request(r, types.WithTenantAPIKeyScope(alice, types.TenantAPIKeyScope{FullAccess: true}), "GET", ip, nil, 403)
		receiptPath := path + "/" + intent.ID + "/run"
		request(r, alice, "GET", receiptPath, nil, 404)
		request(r, bob, "GET", receiptPath, nil, 404)
		request(r, context.Background(), "GET", receiptPath, nil, 401)
		request(r, types.WithTenantAPIKeyScope(alice, types.TenantAPIKeyScope{FullAccess: true}), "GET", receiptPath, nil, 403)
		before := calls
		confirm := map[string]any{"approve_confirmed": true, "idempotency_key": uuid.NewString()}
		request(r, bob, "POST", ip+"/confirm", confirm, 404)
		var run types.CareerInterviewRunRecord
		decode(request(r, alice, "POST", ip+"/confirm", confirm, 202)["data"], &run)
		require.Equal(t, "queued", run.Status)
		var replay types.CareerInterviewRunRecord
		decode(request(disabled, alice, "POST", ip+"/confirm", confirm, 202)["data"], &replay)
		require.Equal(t, run.ID, replay.ID)
		read := request(disabled, alice, "GET", receiptPath, nil, 200)["data"]
		var restored types.CareerInterviewRunRecord
		decode(read, &restored)
		require.Equal(t, run.ID, restored.ID)
		require.Equal(t, intent.ID, restored.IntentID)
		require.NotContains(t, read, "model_input")
		request(r, alice, "GET", "/interviews/"+uuid.NewString()+"/generation-intents/"+intent.ID+"/run", nil, 404)
		request(r, alice, "GET", receiptPath+"?anything=true", nil, 422)

		require.Equal(t, before, calls, "preview/confirm/replay cannot call transport")
		request(r, alice, "POST", ip+"/confirm", map[string]any{"approve_confirmed": true, "idempotency_key": uuid.NewString()}, 409)
		return intent, run, confirm
	}
	runSuccess := func(run types.CareerInterviewRunRecord) types.CareerInterviewGenerationOutput {
		t.Helper()
		before := calls
		require.NoError(t, worker.Run(context.Background(), run.ID))
		require.Equal(t, before+1, calls)
		require.NoError(t, worker.Run(context.Background(), run.ID))
		require.Equal(t, before+1, calls, "same run must never send twice")
		rp := "/interview-generations/" + run.ID
		request(r, bob, "GET", rp, nil, 404)
		request(r, bob, "GET", rp+"/output", nil, 404)
		var latest types.CareerInterviewRunRecord
		decode(request(r, alice, "GET", rp, nil, 200)["data"], &latest)
		require.Equal(t, "succeeded", latest.Status)
		var out types.CareerInterviewGenerationOutput
		decode(request(r, alice, "GET", rp+"/output", nil, 200)["data"], &out)
		return out
	}
	firstIntent, firstRun, firstConfirm := issue(view.Session.ID, 1, "question")
	source := disclosed.Sources[0]
	quote := string([]rune(source.Text)[:1])
	syntheticOutput = types.CareerInterviewQuestionOutput{Text: "请说明这段经历中的具体职责？", SourceReferences: []types.CareerInterviewSourceReference{{SourceID: source.ID, Start: 0, End: 1, Quote: quote}}, AnswerReferences: []types.CareerInterviewAnswerReference{}}
	output := runSuccess(firstRun)
	require.NotNil(t, output.Question)
	require.NotNil(t, output.MessageID)
	require.Nil(t, output.Review)
	decode(request(r, alice, "GET", sessionPath, nil, 200)["data"], &view)
	require.Len(t, view.Messages, 1)
	require.Equal(t, *output.MessageID, view.Messages[0].ID)
	answer := types.CareerInterviewAnswerWrite{ExpectedRevision: view.Session.Revision, QuestionID: view.Messages[0].ID, QuestionSequence: 1, Text: "我参与设计并验证了合成示例。", IdempotencyKey: uuid.NewString()}
	var answered types.CareerInterviewAnswerResult
	decode(request(r, alice, "POST", sessionPath+"/answers", answer, 201)["data"], &answered)
	_, followRun, _ := issue(view.Session.ID, answered.Session.Revision, "followup")
	ref := types.CareerInterviewAnswerReference{AnswerID: answered.Message.ID, Start: 0, End: 3, Quote: "我参与"}
	syntheticOutput = types.CareerInterviewQuestionOutput{Text: "你如何验证这些设计？", SourceReferences: []types.CareerInterviewSourceReference{}, AnswerReferences: []types.CareerInterviewAnswerReference{ref}}
	follow := runSuccess(followRun)
	require.NotNil(t, follow.Question)
	decode(request(r, alice, "GET", sessionPath, nil, 200)["data"], &view)
	require.Len(t, view.Messages, 3)
	answer = types.CareerInterviewAnswerWrite{ExpectedRevision: view.Session.Revision, QuestionID: view.Messages[2].ID, QuestionSequence: 3, Text: "我比较正常和错误输入的测试结果。", IdempotencyKey: uuid.NewString()}
	decode(request(r, alice, "POST", sessionPath+"/answers", answer, 201)["data"], &answered)
	var ended types.CareerInterviewSession
	decode(request(r, alice, "POST", sessionPath+"/end", map[string]any{"expected_revision": answered.Session.Revision}, 200)["data"], &ended)
	_, reviewRun, _ := issue(view.Session.ID, ended.Revision, "review")
	score := 2
	review := types.CareerInterviewReviewOutput{RubricVersion: types.CareerInterviewRubricVersion, AssessmentKind: "model_subjective", Dimensions: []types.CareerInterviewDimension{}}
	for _, id := range []string{"relevance", "reasoning", "evidence_specificity", "communication"} {
		review.Dimensions = append(review.Dimensions, types.CareerInterviewDimension{ID: id, Status: "assessed", Score: &score, Assessment: "合成主观反馈，仅用于协议验证。", Evidence: []types.CareerInterviewAnswerReference{ref}, Improvement: "补充具体的验证步骤。"})
	}
	syntheticOutput = review
	reviewOut := runSuccess(reviewRun)
	require.Nil(t, reviewOut.Question)
	require.Equal(t, "model_subjective", reviewOut.Review.AssessmentKind)
	require.Equal(t, ref, reviewOut.Review.Dimensions[0].Evidence[0])
	// Consumed original-key recovery remains valid after session progress/config off.
	var recovered types.CareerInterviewRunRecord
	decode(request(disabled, alice, "POST", "/interview-generation-intents/"+firstIntent.ID+"/confirm", firstConfirm, 202)["data"], &recovered)
	require.Equal(t, firstRun.ID, recovered.ID)
	unknownSession := create()
	unknownIntent, unknownRun, _ := issue(unknownSession.Session.ID, 1, "question")
	uncertain = true
	before := calls
	_ = worker.Run(context.Background(), unknownRun.ID)
	require.Equal(t, before+1, calls)
	var unknown types.CareerInterviewRunRecord
	decode(request(r, alice, "GET", "/interview-generations/"+unknownRun.ID, nil, 200)["data"], &unknown)
	require.Equal(t, "unknown", unknown.Status)
	require.True(t, unknown.DeliveryMayHaveOccurred)
	var unknownReceipt types.CareerInterviewRunRecord
	decode(request(disabled, alice, "GET", "/interviews/"+unknownSession.Session.ID+"/generation-intents/"+unknownIntent.ID+"/run", nil, 200)["data"], &unknownReceipt)
	require.Equal(t, unknownRun.ID, unknownReceipt.ID)
	require.True(t, unknownReceipt.DeliveryMayHaveOccurred)

	require.NoError(t, worker.Run(context.Background(), unknownRun.ID))
	require.Equal(t, before+1, calls, "unknown delivery must not automatically resend")
	require.EqualValues(t, 1, request(r, alice, "GET", "/interviews/"+unknownSession.Session.ID+"/generations?limit=1&offset=0", nil, 200)["total"])
	// Fresh disclosure is allowed only as an explicit new request; no confirmation
	// is sent here. Its sticky warning must not disappear after unknown delivery.
	var fresh types.CareerInterviewIntentView
	decode(request(r, alice, "POST", "/interviews/"+unknownSession.Session.ID+"/generation-intents", types.CareerInterviewIntentWrite{ExpectedRevision: 1, Operation: "question", ModelID: model.ID}, 201)["data"], &fresh)
	require.True(t, fresh.DeliveryWarning)
	require.NotNil(t, fresh.ParentRunID)
	require.Equal(t, unknownRun.ID, *fresh.ParentRunID)
	require.Equal(t, before+1, calls, "new preview is not another send")
	exerciseMemoryInterviewContextHTTP(t, db, r, disabled, alice, bob, model.ID, worker, request, create, &calls,
		func(intent types.CareerInterviewIntentView, output any, unknown bool) {
			disclosed, frozenDisclosure, syntheticOutput, uncertain = intent.ModelInput, intent.Disclosure, output, unknown
		}, view.Session.ID, reviewRun.ID)
	frozenDisclosure = nil
	return func() {
		before := calls
		request(r, alice, "GET", "/interview-generations/"+firstRun.ID, nil, 404)
		request(r, alice, "GET", sessionPath+"/generation-intents/"+firstIntent.ID+"/run", nil, 404)
		request(r, alice, "GET", "/interview-generations/"+reviewRun.ID+"/output", nil, 404)
		request(disabled, alice, "POST", "/interview-generation-intents/"+firstIntent.ID+"/confirm", firstConfirm, 404)
		request(r, alice, "GET", sessionPath+"/generations", nil, 404)
		_ = worker.Run(context.Background(), unknownRun.ID)
		require.Equal(t, before, calls, "source deletion cannot replay a send")
	}
}
