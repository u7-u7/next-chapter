package router

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/mcpserver"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Called with real private source snapshots from the existing native extraction
// / structure / match integration chain. Adds no parser or model invocation.
// Question SQL below is ONLY a synthetic trusted-storage fixture, never a
// generation endpoint, consented provider result, or evidence of AI quality.
func exerciseInterviewSessionHTTP(t *testing.T, db *gorm.DB, alice, bob context.Context, resume, job types.CareerStructure) func() {
	t.Helper()
	for _, table := range []string{"career_source_quotas", "career_documents", "career_document_versions", "career_extraction_runs", "career_structure_sets", "career_structure_snapshots", "career_match_reports"} {
		require.True(t, db.Migrator().HasTable(table), "missing production migration dependency: "+table)
	}
	if !db.Migrator().HasTable(&types.CareerInterviewRecord{}) {
		raw, e := os.ReadFile(filepath.Join("../../migrations/versioned", "000146_career_interview_sessions.up.sql"))
		require.NoError(t, e)
		require.NoError(t, db.Exec(string(raw)).Error)
	}
	r := gin.New()
	r.ContextWithFallback = true
	r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler(), middleware.NewAPIKeyRouteAuthorizer().Middleware())
	enabled := true
	RegisterCareerInterviewRoutes(r.Group("/api/v1"), handler.NewCareerInterviewHandler(service.NewCareerInterviewService(repository.NewCareerInterviewRepository(db))), &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	encode := func(v any) string { raw, e := json.Marshal(v); require.NoError(t, e); return string(raw) }
	request := func(ctx context.Context, method, path string, body any, status int) map[string]any {
		t.Helper()
		raw := ""
		if body != nil {
			raw = encode(body)
		}
		req := httptest.NewRequest(method, "/api/v1/career/interviews"+path, strings.NewReader(raw)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		r.ServeHTTP(out, req)
		require.Equal(t, status, out.Code, out.Body.String())
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
		require.Equal(t, "nosniff", out.Header().Get("X-Content-Type-Options"))
		for _, field := range []string{"subject_id", "tenant_id", "request_key", "fingerprint", "next_sequence"} {
			require.NotContains(t, out.Body.String(), `"`+field+`"`)
		}
		if status >= 400 {
			require.NotContains(t, out.Body.String(), "SYNTHETIC_PRIVATE")
		}
		var v map[string]any
		require.NoError(t, json.Unmarshal(out.Body.Bytes(), &v))
		return v
	}
	decodeView := func(v any) types.CareerInterviewView {
		var x types.CareerInterviewView
		require.NoError(t, json.Unmarshal([]byte(encode(v)), &x))
		return x
	}
	create := types.CareerInterviewCreateWrite{Mode: "tech", ResumeStructureID: resume.ID, ResumeRevision: resume.Revision, JobStructureID: job.ID, JobRevision: job.Revision, IdempotencyKey: uuid.NewString()}
	view := decodeView(request(alice, "POST", "", create, 201)["data"])
	id := view.Session.ID
	path := "/" + id
	require.Equal(t, "draft", view.Session.Status)
	require.EqualValues(t, 1, view.Session.Revision)
	require.Empty(t, view.Messages)
	replay := decodeView(request(alice, "POST", "", create, 201)["data"])
	require.Equal(t, id, replay.Session.ID)
	require.Equal(t, view.Session.Basis, decodeView(request(alice, "GET", path, nil, 200)["data"]).Session.Basis)
	require.EqualValues(t, 1, request(alice, "GET", "?mode=tech&status=draft&limit=1&offset=0", nil, 200)["total"])
	request(bob, "GET", path, nil, 404)
	request(bob, "POST", "", create, 404)
	request(context.Background(), "GET", path, nil, 401)
	request(types.WithTenantAPIKeyScope(alice, types.TenantAPIKeyScope{FullAccess: true}), "GET", path, nil, 403)
	answer := types.CareerInterviewAnswerWrite{ExpectedRevision: 1, QuestionID: uuid.NewString(), QuestionSequence: 1, Text: "SYNTHETIC_PRIVATE回答", IdempotencyKey: uuid.NewString()}
	request(alice, "POST", path+"/answers", answer, 409) // draft has no real question
	request(alice, "POST", path+"/end", map[string]any{"expected_revision": 1}, 409)
	syntheticQuestion := func(session string) types.CareerInterviewMessageRecord {
		var row types.CareerInterviewRecord
		require.NoError(t, db.Take(&row, "id=?", session).Error)
		q := types.CareerInterviewMessageRecord{ID: uuid.NewString(), TenantID: row.TenantID, SubjectID: row.SubjectID, SessionID: session, Sequence: row.NextSequence, Role: "assistant", Kind: "question", Text: "SYNTHETIC_PRIVATE存储测试问题，不是模型生成", CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
			if e := tx.Create(&q).Error; e != nil {
				return e
			}
			result := tx.Model(&types.CareerInterviewRecord{}).Where("id=? AND revision=?", session, row.Revision).Updates(map[string]any{"status": "active", "revision": row.Revision + 1, "next_sequence": row.NextSequence + 1, "updated_at": time.Now().UTC().Truncate(time.Microsecond)})
			if result.Error != nil {
				return result.Error
			}
			require.EqualValues(t, 1, result.RowsAffected)
			return nil
		}))
		return q
	}
	q := syntheticQuestion(id)
	answer.ExpectedRevision = 2
	answer.QuestionID = q.ID
	answer.QuestionSequence = q.Sequence
	request(bob, "POST", path+"/answers", answer, 404)
	first := request(alice, "POST", path+"/answers", answer, 201)["data"].(map[string]any)
	require.Equal(t, "SYNTHETIC_PRIVATE回答", first["message"].(map[string]any)["text"])
	require.JSONEq(t, encode(first), encode(request(alice, "POST", path+"/answers", answer, 201)["data"]))
	competing := answer
	competing.IdempotencyKey = uuid.NewString()
	request(alice, "POST", path+"/answers", competing, 409)
	q2 := syntheticQuestion(id)
	request(alice, "POST", path+"/end", map[string]any{"expected_revision": 4}, 409) // unanswered slot
	skip := types.CareerInterviewAnswerWrite{ExpectedRevision: 4, QuestionID: q2.ID, QuestionSequence: q2.Sequence, Text: "", Skipped: true, IdempotencyKey: uuid.NewString()}
	skipped := request(alice, "POST", path+"/answers", skip, 201)["data"].(map[string]any)["message"].(map[string]any)
	require.Equal(t, "skipped", skipped["kind"])
	require.Equal(t, "", skipped["text"])
	request(alice, "POST", path+"/end", map[string]any{"expected_revision": 4}, 409)
	ended := request(alice, "POST", path+"/end", map[string]any{"expected_revision": 5}, 200)["data"].(map[string]any)
	require.Equal(t, "ended", ended["status"])
	require.EqualValues(t, 6, ended["revision"])
	request(alice, "POST", path+"/end", map[string]any{"expected_revision": 6}, 409)
	lateReplay := request(alice, "POST", path+"/answers", answer, 201)["data"].(map[string]any)
	require.Equal(t, "ended", lateReplay["session"].(map[string]any)["status"])
	require.Equal(t, first["message"].(map[string]any)["id"], lateReplay["message"].(map[string]any)["id"])
	create2 := create
	create2.IdempotencyKey = uuid.NewString()
	second := decodeView(request(alice, "POST", "", create2, 201)["data"])
	path2 := "/" + second.Session.ID
	request(alice, "POST", path2+"/cancel", map[string]any{"expected_revision": 1}, 200)
	request(alice, "POST", path2+"/cancel", map[string]any{"expected_revision": 2}, 409)
	// Current membership is re-read despite earlier success and a cached context.
	require.NoError(t, db.Exec("UPDATE tenant_members SET status='inactive' WHERE user_id='alice' AND tenant_id=11").Error)
	request(alice, "GET", path, nil, 403)
	request(alice, "POST", path+"/answers", answer, 403)
	require.NoError(t, db.Exec("UPDATE tenant_members SET status='active' WHERE user_id='alice' AND tenant_id=11").Error)
	request(alice, "DELETE", path, map[string]any{"expected_revision": 5}, 409)
	request(alice, "DELETE", path, map[string]any{"expected_revision": 6}, 200)
	request(alice, "GET", path, nil, 404)
	request(alice, "POST", "", create, 404)
	// Deleting a session must not delete either of its original private sources.
	_, e := repository.NewCareerStructureRepository(db).Get(alice, resume.ID, resume.Revision)
	require.NoError(t, e)
	_, e = repository.NewCareerStructureRepository(db).Get(alice, job.ID, job.Revision)
	require.NoError(t, e)
	return func() {
		request(alice, "GET", path2, nil, 404)
		request(alice, "POST", "", create2, 404)
		var messages int64
		require.NoError(t, db.Model(&types.CareerInterviewMessageRecord{}).Where("session_id=?", second.Session.ID).Count(&messages).Error)
		require.Zero(t, messages)
		var receipt types.CareerInterviewReceipt
		require.NoError(t, db.Where("request_key=?", fmt.Sprintf("%x", sha256.Sum256([]byte(create2.IdempotencyKey)))).Take(&receipt).Error)
		require.Empty(t, receipt.Fingerprint)
		require.Nil(t, receipt.SessionID)
		require.Nil(t, receipt.MessageID)
	}
}
func TestCareerInterviewProductionRouterRegistration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("LOCAL_STORAGE_BASE_DIR", t.TempDir())
	t.Setenv("WEKNORA_WEB_DIR", "")
	r := NewRouter(RouterParams{Config: &config.Config{}, SystemHandler: &handler.SystemHandler{}, MCPServer: &mcpserver.Server{}, MCPEndpointService: &stubMCPEndpointServiceForRoutes{}, CareerInterviewHandler: &handler.CareerInterviewHandler{}})
	routes := map[string]bool{}
	count := 0
	for _, route := range r.Routes() {
		if strings.HasPrefix(route.Path, "/api/v1/career/interviews") {
			count++
			routes[route.Method+" "+route.Path] = true
			require.NotContains(t, route.Path, "question")
			require.NotContains(t, route.Path, "source")
			require.NotContains(t, route.Path, "generation")
		}
	}
	require.Equal(t, 7, count)
	for _, expected := range []string{"POST /api/v1/career/interviews", "GET /api/v1/career/interviews", "GET /api/v1/career/interviews/:session_id", "POST /api/v1/career/interviews/:session_id/answers", "POST /api/v1/career/interviews/:session_id/end", "POST /api/v1/career/interviews/:session_id/cancel", "DELETE /api/v1/career/interviews/:session_id"} {
		require.True(t, routes[expected], expected)
	}
}
