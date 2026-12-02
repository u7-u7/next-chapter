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
	"time"
)

// Invoked only after the native private PDF/DOCX -> structure -> reviewed match
// PG chain. No SQL plan/checkin fixture, model call or resource URL fetch is used.
// The caller performs real source deletion, then invokes the returned assertions.
func exerciseRoadmapHTTP(t *testing.T, db *gorm.DB, alice, bob context.Context, report types.CareerMatchReport) func() {
	t.Helper()
	if !db.Migrator().HasTable("career_roadmaps") {
		raw, e := os.ReadFile(filepath.Join("../../migrations/versioned", "000151_career_roadmaps.up.sql"))
		require.NoError(t, e)
		require.NoError(t, db.Exec(string(raw)).Error)
	}
	r := gin.New()
	r.ContextWithFallback = true
	r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler(), middleware.NewAPIKeyRouteAuthorizer().Middleware())
	enabled := true
	RegisterCareerRoadmapRoutes(r.Group("/api/v1"), handler.NewCareerRoadmapHandler(service.NewCareerRoadmapService(repository.NewCareerRoadmapRepository(db))), &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	encode := func(v any) string { raw, e := json.Marshal(v); require.NoError(t, e); return string(raw) }
	request := func(ctx context.Context, method, path string, body any, status int) map[string]any {
		t.Helper()
		raw := ""
		if body != nil {
			raw = encode(body)
		}
		req := httptest.NewRequest(method, "/api/v1/career/roadmaps"+path, strings.NewReader(raw)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		r.ServeHTTP(out, req)
		require.Equal(t, status, out.Code, out.Body.String())
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
		require.Equal(t, "nosniff", out.Header().Get("X-Content-Type-Options"))
		for _, field := range []string{"subject_id", "tenant_id", "request_key", "fingerprint"} {
			require.NotContains(t, out.Body.String(), `"`+field+`"`)
		}
		if status >= 400 {
			require.NotContains(t, out.Body.String(), "SYNTHETIC_PRIVATE")
		}
		var v map[string]any
		require.NoError(t, json.Unmarshal(out.Body.Bytes(), &v))
		return v
	}
	decode := func(v any, target any) { require.NoError(t, json.Unmarshal([]byte(encode(v)), target)) }
	require.NotEmpty(t, report.Assessments)
	zone, e := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, e)
	now := time.Now().In(zone)
	today := now.Format("2006-01-02")
	tomorrow := now.AddDate(0, 0, 1).Format("2006-01-02")
	firstID, secondID := uuid.NewString(), uuid.NewString()
	source := types.CareerRoadmapSourceRef{Kind: "match_requirement", ReportID: report.ID, Revision: report.Revision, RequirementID: report.Assessments[0].RequirementID}
	first := types.CareerRoadmapTask{ID: firstID, Title: "SYNTHETIC_PRIVATE用户确认学习内容", Description: "手动计划，不宣称匹配报告证明技能不足", SkillKeys: []string{"Go"}, EstimateMinutes: 30, ScheduledDate: today, DependencyIDs: []string{}, Resources: []types.CareerRoadmapResource{{Title: "用户提供的未验证链接", URL: "https://example.invalid/course"}}, SourceRefs: []types.CareerRoadmapSourceRef{source}}
	second := types.CareerRoadmapTask{ID: secondID, Title: "手动练习", Description: "自行记录学习进展", SkillKeys: []string{"Go"}, EstimateMinutes: 30, ScheduledDate: tomorrow, DependencyIDs: []string{firstID}, Resources: []types.CareerRoadmapResource{}, SourceRefs: []types.CareerRoadmapSourceRef{}}
	create := types.CareerRoadmapCreateWrite{CareerRoadmapPlanContent: types.CareerRoadmapPlanContent{ConfirmedGoal: types.CareerRoadmapGoal{Title: "用户明确确认的目标", TargetRole: "开发", Skills: []string{"Go"}, UserConfirmed: true}, Timezone: "Asia/Shanghai", WindowStart: today, DailyCapacityMinutes: 30, Tasks: []types.CareerRoadmapTask{first, second}}, ExplicitConfirm: true, IdempotencyKey: uuid.NewString()}
	request(bob, "POST", "", create, 404)
	request(context.Background(), "POST", "", create, 401)
	request(types.WithTenantAPIKeyScope(alice, types.TenantAPIKeyScope{FullAccess: true}), "POST", "", create, 403)
	var view types.CareerRoadmapView
	decode(request(alice, "POST", "", create, 201)["data"], &view)
	id := view.ID
	path := "/" + id
	require.EqualValues(t, 1, view.Revision)
	require.Equal(t, "manual_confirmed", view.Origin)
	require.Equal(t, "unverified", view.ResourceVerification)
	require.Len(t, view.Tasks, 2)
	request(bob, "GET", path, nil, 404)
	request(bob, "POST", path+"/reschedule-preview", types.CareerRoadmapPreviewWrite{ExpectedRevision: 1, WindowStart: today, DailyCapacityMinutes: 30}, 404)
	editContent := view.CareerRoadmapPlanContent
	editContent.ConfirmedGoal.Title = "用户修改的手动目标"
	edit := types.CareerRoadmapEditWrite{CareerRoadmapPlanContent: editContent, ExpectedRevision: 1, ExplicitConfirm: true, IdempotencyKey: uuid.NewString()}
	decode(request(alice, "PUT", path, edit, 200)["data"], &view)
	require.EqualValues(t, 2, view.Revision)
	var original types.CareerRoadmapView
	decode(request(alice, "POST", "", create, 201)["data"], &original)
	require.Equal(t, id, original.ID)
	require.EqualValues(t, 1, original.Revision)
	require.Equal(t, create.ConfirmedGoal.Title, original.ConfirmedGoal.Title)
	createConflict := create
	createConflict.ConfirmedGoal.Title = "different payload"
	request(alice, "POST", "", createConflict, 409)
	firstCheckin := types.CareerRoadmapCheckinWrite{ExpectedRevision: view.Revision, TaskID: firstID, Kind: "complete", Note: "SYNTHETIC_PRIVATE自报完成，不代表掌握", ReportedDate: today, IdempotencyKey: uuid.NewString()}
	decode(request(alice, "POST", path+"/checkins", firstCheckin, 201)["data"], &view)
	require.Len(t, view.Checkins, 1)
	firstEventID := view.Checkins[0].ID
	var oldComplete types.CareerRoadmapView
	decode(request(alice, "POST", path+"/checkins", firstCheckin, 201)["data"], &oldComplete)
	require.Equal(t, view.Revision, oldComplete.Revision)
	require.Len(t, oldComplete.Checkins, 1)
	previewApply := func(start string) {
		t.Helper()
		input := types.CareerRoadmapPreviewWrite{ExpectedRevision: view.Revision, WindowStart: start, DailyCapacityMinutes: 30}
		var preview types.CareerRoadmapPreview
		decode(request(alice, "POST", path+"/reschedule-preview", input, 200)["data"], &preview)
		require.Equal(t, types.CareerRoadmapScheduleAlgorithm, preview.AlgorithmVersion)
		require.Len(t, preview.Digest, 64)
		require.Len(t, preview.Assignments, 1)
		require.Equal(t, secondID, preview.Assignments[0].TaskID)
		require.Equal(t, tomorrow, preview.Assignments[0].ScheduledDate, "completed task uses today's capacity; otherwise earliest next-window date")
		apply := types.CareerRoadmapRescheduleWrite{CareerRoadmapPreviewWrite: input, AlgorithmVersion: preview.AlgorithmVersion, Assignments: preview.Assignments, Digest: preview.Digest, ExplicitConfirm: true, IdempotencyKey: uuid.NewString()}
		decode(request(alice, "POST", path+"/reschedules", apply, 200)["data"], &view)
		require.JSONEq(t, encode(first), encode(view.Tasks[0]), "completed content/evidence/date must be immutable")
		var replay types.CareerRoadmapView
		decode(request(alice, "POST", path+"/reschedules", apply, 200)["data"], &replay)
		require.Equal(t, view.Revision, replay.Revision)
		tampered := apply
		tampered.ExpectedRevision = view.Revision
		tampered.IdempotencyKey = uuid.NewString()
		tampered.Digest = strings.Repeat("0", 64)
		request(alice, "POST", path+"/reschedules", tampered, 409)
	}
	previewApply(tomorrow)
	require.Equal(t, today, view.Tasks[0].ScheduledDate, "completed history may be outside new 30-day window")
	previewApply(today)
	changedCompleted := view.CareerRoadmapPlanContent
	changedCompleted.Tasks = append([]types.CareerRoadmapTask{}, view.Tasks...)
	changedCompleted.Tasks[0].Description = "silently changed"
	request(alice, "PUT", path, types.CareerRoadmapEditWrite{CareerRoadmapPlanContent: changedCompleted, ExpectedRevision: view.Revision, ExplicitConfirm: true, IdempotencyKey: uuid.NewString()}, 409)
	secondCheckin := types.CareerRoadmapCheckinWrite{ExpectedRevision: view.Revision, TaskID: secondID, Kind: "complete", Note: "提前完成的自报记录", ReportedDate: today, IdempotencyKey: uuid.NewString()}
	decode(request(alice, "POST", path+"/checkins", secondCheckin, 201)["data"], &view)
	require.Len(t, view.Checkins, 2)
	secondEventID := view.Checkins[1].ID
	revoke := func(eventID string, status int) {
		t.Helper()
		body := types.CareerRoadmapRevokeWrite{ExpectedRevision: view.Revision, Reason: "用户更正自报记录", IdempotencyKey: uuid.NewString()}
		data := request(alice, "POST", path+"/checkins/"+eventID+"/revoke", body, status)
		if status == 200 {
			decode(data["data"], &view)
		}
	}
	revoke(firstEventID, 409)
	revoke(secondEventID, 200)
	revoke(firstEventID, 200)
	require.Len(t, view.Checkins, 2)
	require.Len(t, view.Revocations, 2)
	for _, progress := range view.TaskProgress {
		require.Equal(t, "planned", progress.Status)
	}
	var historical types.CareerRoadmapView
	decode(request(alice, "GET", path+"?revision=1", nil, 200)["data"], &historical)
	require.Empty(t, historical.Checkins)
	require.Equal(t, create.ConfirmedGoal.Title, historical.ConfirmedGoal.Title)
	revisions := request(alice, "GET", path+"/revisions?limit=1&offset=0", nil, 200)
	require.Len(t, revisions["data"].([]any), 1)
	require.Greater(t, revisions["total"].(float64), float64(1))
	request(alice, "GET", "?limit=1&offset=0", nil, 200)
	// A pure manual plan has no source dependency and survives unrelated source delete.
	manual := create
	manual.IdempotencyKey = uuid.NewString()
	manual.Tasks = append([]types.CareerRoadmapTask{}, create.Tasks...)
	manual.Tasks[0].SourceRefs = []types.CareerRoadmapSourceRef{}
	manual.Tasks[0].Description = "完全手动，与源删除无关"
	var manualView types.CareerRoadmapView
	decode(request(alice, "POST", "", manual, 201)["data"], &manualView)
	verifyMemorySourceDeletion := exerciseMemoryHTTP(t, db, alice, bob, report, view, firstEventID)
	return func() {
		verifyMemorySourceDeletion()
		request(alice, "GET", path, nil, 404)
		request(alice, "GET", path+"?revision=1", nil, 404)
		request(alice, "POST", "", create, 404)
		request(alice, "POST", path+"/checkins", firstCheckin, 404)
		request(alice, "GET", "/"+manualView.ID, nil, 200)
		deletion := types.CareerRoadmapDeleteWrite{ExpectedRevision: manualView.Revision, IdempotencyKey: uuid.NewString()}
		request(alice, "DELETE", "/"+manualView.ID, deletion, 200)
		request(alice, "DELETE", "/"+manualView.ID, deletion, 200)
		request(alice, "GET", "/"+manualView.ID, nil, 404)
		request(alice, "POST", "", manual, 404)
	}
}
