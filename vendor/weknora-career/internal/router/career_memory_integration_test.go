package router

import (
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Runs inside the native-source -> reviewed-match -> actual roadmap/checkin PG
// chain. No memory, confirmation, or checkin is fabricated with SQL.
func exerciseMemoryHTTP(t *testing.T, db *gorm.DB, alice, bob context.Context, report types.CareerMatchReport, roadmap types.CareerRoadmapView, checkinID string) func() {
	t.Helper()
	if !db.Migrator().HasTable("career_memories") {
		raw, e := os.ReadFile(filepath.Join("../../migrations/versioned", "000152_career_memories.up.sql"))
		require.NoError(t, e)
		require.NoError(t, db.Exec(string(raw)).Error)
	}
	assertAbsent := func(id string) {
		t.Helper()
		for _, entry := range []struct{ table, column string }{{"career_memories", "id"}, {"career_memory_snapshots", "memory_id"}, {"career_memory_source_links", "memory_id"}} {
			var count int64
			require.NoError(t, db.Table(entry.table).Where(entry.column+" = ?", id).Count(&count).Error)
			require.Zero(t, count, entry.table)
		}
	}
	r := gin.New()
	r.ContextWithFallback = true
	r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler(), middleware.NewAPIKeyRouteAuthorizer().Middleware())
	enabled := true
	RegisterCareerMemoryRoutes(r.Group("/api/v1"), handler.NewCareerMemoryHandler(service.NewCareerMemoryService(repository.NewCareerMemoryRepository(db))), &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	encode := func(v any) string { b, e := json.Marshal(v); require.NoError(t, e); return string(b) }
	request := func(ctx context.Context, method, path string, body any, status int) map[string]any {
		t.Helper()
		raw := ""
		if body != nil {
			raw = encode(body)
		}
		req := httptest.NewRequest(method, "/api/v1/career/memories"+path, strings.NewReader(raw)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		r.ServeHTTP(out, req)
		require.Equal(t, status, out.Code, out.Body.String())
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
		for _, field := range []string{"tenant_id", "subject_id", "request_key", "fingerprint"} {
			require.NotContains(t, out.Body.String(), `"`+field+`"`)
		}
		if status >= 400 {
			require.NotContains(t, out.Body.String(), "SYNTHETIC_PRIVATE")
		}
		var result map[string]any
		require.NoError(t, json.Unmarshal(out.Body.Bytes(), &result))
		return result
	}
	decode := func(v any, target any) { require.NoError(t, json.Unmarshal([]byte(encode(v)), target)) }
	linked := types.CareerMemoryCreateWrite{CareerMemoryContent: types.CareerMemoryContent{Kind: "fact", Content: "SYNTHETIC_PRIVATE我希望依据岗位要求规划练习"}, SourceRefs: []types.CareerMemorySourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: int64(report.Revision), RequirementID: report.Assessments[0].RequirementID}}, IdempotencyKey: uuid.NewString()}
	request(bob, "POST", "", linked, 404)
	request(context.Background(), "POST", "", linked, 401)
	request(types.WithTenantAPIKeyScope(alice, types.TenantAPIKeyScope{FullAccess: true}), "POST", "", linked, 403)
	var view types.CareerMemoryView
	decode(request(alice, "POST", "", linked, 201)["data"], &view)
	id := view.ID
	path := "/" + id
	require.EqualValues(t, 1, view.Revision)
	require.Equal(t, types.CareerMemoryPending, view.Status)
	require.Nil(t, view.ConfirmedRevision)
	require.Equal(t, "not_connected", view.ContextUse)
	require.Equal(t, "not_indexed", view.IndexState)
	request(bob, "GET", path, nil, 404)
	confirm := types.CareerMemoryConfirmWrite{ExpectedRevision: 1, ExplicitConfirm: true, IdempotencyKey: uuid.NewString()}
	noConsent := confirm
	noConsent.ExplicitConfirm = false
	request(alice, "POST", path+"/confirm", noConsent, 422)
	decode(request(alice, "POST", path+"/confirm", confirm, 200)["data"], &view)
	require.EqualValues(t, 2, view.Revision)
	require.Equal(t, types.CareerMemoryConfirmed, view.Status)
	require.NotNil(t, view.ConfirmedRevision)
	require.Equal(t, view.Revision, *view.ConfirmedRevision)
	edit := types.CareerMemoryEditWrite{CareerMemoryContent: types.CareerMemoryContent{Kind: "preference", Content: "SYNTHETIC_PRIVATE用户明确修订的偏好"}, ExpectedRevision: 2, IdempotencyKey: uuid.NewString()}
	decode(request(alice, "PUT", path, edit, 200)["data"], &view)
	require.EqualValues(t, 3, view.Revision)
	require.Equal(t, types.CareerMemoryPending, view.Status)
	require.Nil(t, view.ConfirmedRevision)
	var historical types.CareerMemoryView
	decode(request(alice, "GET", path+"?revision=2", nil, 200)["data"], &historical)
	require.Equal(t, types.CareerMemoryConfirmed, historical.Status)
	require.Equal(t, "not_connected", historical.ContextUse)
	decode(request(alice, "POST", path+"/confirm", confirm, 200)["data"], &historical)
	require.EqualValues(t, 2, historical.Revision)
	decode(request(alice, "GET", path, nil, 200)["data"], &view)
	require.EqualValues(t, 3, view.Revision)
	require.Equal(t, types.CareerMemoryPending, view.Status)
	conflict := edit
	conflict.Content = "different"
	request(alice, "PUT", path, conflict, 409)
	list := request(alice, "GET", "?limit=1&offset=0", nil, 200)["data"].(map[string]any)
	require.Len(t, list["items"].([]any), 1)
	history := request(alice, "GET", path+"/revisions?limit=1&offset=0", nil, 200)["data"].(map[string]any)
	require.GreaterOrEqual(t, history["total"].(float64), float64(3))
	manual := linked
	manual.SourceRefs = []types.CareerMemorySourceRef{}
	manual.IdempotencyKey = uuid.NewString()
	var manualView types.CareerMemoryView
	decode(request(alice, "POST", "", manual, 201)["data"], &manualView)
	cancelled := manual
	cancelled.IdempotencyKey = uuid.NewString()
	var cancelledView types.CareerMemoryView
	decode(request(alice, "POST", "", cancelled, 201)["data"], &cancelledView)
	cancellation := types.CareerMemoryDeleteWrite{ExpectedRevision: cancelledView.Revision, IdempotencyKey: uuid.NewString()}
	assertDeleted := func(v map[string]any) {
		t.Helper()
		var outcome types.CareerMemoryDeletionResult
		decode(v["data"], &outcome)
		require.True(t, outcome.Deleted)
		require.Equal(t, "db_absence_verified", outcome.DatabaseState)
		require.Equal(t, "not_indexed", outcome.IndexState)
		// Erased links cannot prove a provider never received earlier context.
		require.Equal(t, "not_recalled", outcome.ExternalPublication)
		require.Equal(t, "not_verified", outcome.CacheState)
	}
	assertDeleted(request(alice, "POST", "/"+cancelledView.ID+"/reject", cancellation, 200))
	assertDeleted(request(alice, "POST", "/"+cancelledView.ID+"/reject", cancellation, 200))
	request(alice, "GET", "/"+cancelledView.ID, nil, 404)
	request(alice, "POST", "", cancelled, 404)
	assertAbsent(cancelledView.ID)
	roadmapCandidate := manual
	roadmapCandidate.IdempotencyKey = uuid.NewString()
	roadmapCandidate.Content = "SYNTHETIC_PRIVATE曾自行报告完成练习，不证明技能掌握"
	roadmapCandidate.SourceRefs = []types.CareerMemorySourceRef{{Kind: "roadmap_checkin", RoadmapID: roadmap.ID, Revision: roadmap.Revision, CheckinID: checkinID}}
	var progressMemory types.CareerMemoryView
	decode(request(alice, "POST", "", roadmapCandidate, 201)["data"], &progressMemory)
	require.True(t, progressMemory.SourceState.CheckinRevoked)
	require.True(t, progressMemory.SourceState.Changed)
	require.Len(t, progressMemory.SourceEvidence, 1)
	require.Equal(t, "self_reported", progressMemory.SourceEvidence[0].Classification)
	exerciseMemoryProjectionHTTP(t, db, alice, bob)
	return func() {
		request(alice, "GET", path, nil, 404)
		request(alice, "GET", path+"?revision=2", nil, 404)
		request(alice, "POST", "", linked, 404)
		request(alice, "POST", path+"/confirm", confirm, 404)
		request(alice, "GET", "/"+progressMemory.ID, nil, 404)
		request(alice, "POST", "", roadmapCandidate, 404)
		request(alice, "GET", "/"+manualView.ID, nil, 200)
		removal := types.CareerMemoryDeleteWrite{ExpectedRevision: manualView.Revision, IdempotencyKey: uuid.NewString()}
		assertDeleted(request(alice, "DELETE", "/"+manualView.ID, removal, 200))
		assertDeleted(request(alice, "DELETE", "/"+manualView.ID, removal, 200))
		request(alice, "POST", "", manual, 404)
		assertAbsent(id)
		assertAbsent(progressMemory.ID)
		assertAbsent(manualView.ID)
	}
}
