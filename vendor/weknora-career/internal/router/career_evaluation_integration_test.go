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

// The caller supplies real private persisted native-parser source bases. All
// evaluation datasets and observations below are created through actual HTTP+PG.
func exerciseEvaluationHTTP(t *testing.T, db *gorm.DB, alice, bob context.Context, resume, job types.CareerStructureBasis) func() {
	t.Helper()
	if !db.Migrator().HasTable("career_evaluation_datasets") {
		migration, e := os.ReadFile(filepath.Join("../../migrations/versioned", "000153_career_evaluation.up.sql"))
		require.NoError(t, e)
		require.NoError(t, db.Exec(string(migration)).Error)
	}
	assertAbsent := func(id string) {
		t.Helper()
		for _, entry := range []struct{ table, column string }{{"career_evaluation_datasets", "id"}, {"career_evaluation_snapshots", "dataset_id"}, {"career_evaluation_evidence", "dataset_id"}, {"career_evaluation_observations", "dataset_id"}} {
			var count int64
			require.NoError(t, db.Table(entry.table).Where(entry.column+" = ?", id).Count(&count).Error)
			require.Zero(t, count, entry.table)
		}
	}
	r := gin.New()
	r.ContextWithFallback = true
	r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler(), middleware.NewAPIKeyRouteAuthorizer().Middleware())
	enabled := true
	RegisterCareerEvaluationRoutes(r.Group("/api/v1"), handler.NewCareerEvaluationHandler(service.NewCareerEvaluationService(repository.NewCareerEvaluationRepository(db))), &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	encode := func(v any) string { b, e := json.Marshal(v); require.NoError(t, e); return string(b) }
	request := func(ctx context.Context, method, path string, body any, status int) map[string]any {
		t.Helper()
		raw := ""
		if body != nil {
			raw = encode(body)
		}
		req := httptest.NewRequest(method, "/api/v1/career/evaluation/datasets"+path, strings.NewReader(raw)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		r.ServeHTTP(out, req)
		require.Equal(t, status, out.Code, out.Body.String())
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
		require.Equal(t, "nosniff", out.Header().Get("X-Content-Type-Options"))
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
	ids := []string{uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()}
	evidence := []types.CareerEvaluationEvidenceInput{}
	for i := 0; i < 4; i++ {
		evidence = append(evidence, types.CareerEvaluationEvidenceInput{ID: ids[i], DocumentKind: job.DocumentKind, DocumentID: job.DocumentID, VersionID: job.VersionID, ExtractionRunID: job.ExtractionRunID, Start: i, End: i + 1})
	}
	evidence = append(evidence, types.CareerEvaluationEvidenceInput{ID: ids[4], DocumentKind: resume.DocumentKind, DocumentID: resume.DocumentID, VersionID: resume.VersionID, ExtractionRunID: resume.ExtractionRunID, Start: 0, End: 1})
	c1, c2, c3 := uuid.NewString(), uuid.NewString(), uuid.NewString()
	content := types.CareerEvaluationDatasetContent{Title: "SYNTHETIC_PRIVATE人工标注集", Evidence: evidence, Cases: []types.CareerEvaluationCase{{ID: c1, Question: "用户人工标注的问题", AnnotationState: "human_confirmed", RelevantEvidenceIDs: []string{ids[0], ids[2]}, ReferenceAnswer: "人工参考，不是系统验证事实"}, {ID: c2, Question: "尚未标注", AnnotationState: "unlabeled", RelevantEvidenceIDs: []string{}, ReferenceAnswer: ""}, {ID: c3, Question: "人工认为无相关证据", AnnotationState: "human_confirmed", RelevantEvidenceIDs: []string{}, ReferenceAnswer: ""}}}
	create := types.CareerEvaluationDatasetCreateWrite{CareerEvaluationDatasetContent: content, ExplicitConfirm: true, IdempotencyKey: uuid.NewString()}
	request(bob, "POST", "", create, 404)
	request(context.Background(), "POST", "", create, 401)
	request(types.WithTenantAPIKeyScope(alice, types.TenantAPIKeyScope{FullAccess: true}), "POST", "", create, 403)
	var dataset types.CareerEvaluationDatasetView
	decode(request(alice, "POST", "", create, 201)["data"], &dataset)
	require.EqualValues(t, 1, dataset.Revision)
	require.Len(t, dataset.Evidence, 5)
	for _, unit := range dataset.Evidence {
		require.NotEmpty(t, unit.Quote)
		require.Len(t, unit.QuoteSHA256, 64)
		require.Len(t, unit.Basis.TextSHA256, 64)
	}
	id := dataset.ID
	path := "/" + id
	request(bob, "GET", path, nil, 404)
	latency := int64(100)
	observed := types.CareerEvaluationObservationWrite{CareerEvaluationObservationContent: types.CareerEvaluationObservationContent{DatasetRevision: 1, K: 3, ProviderLabel: "用户报告的Native标签，未经验证", Cases: []types.CareerEvaluationCaseObservation{
		{CaseID: c1, State: "observed", Reason: "", RetrievedEvidenceIDs: []string{ids[1], ids[0], ids[3]}, Answer: "回答", Citations: []types.CareerEvaluationCitation{{AnswerStart: 0, AnswerEnd: 1, EvidenceID: ids[0], Support: "supported"}}, ReportedLatencyMS: &latency},
		{CaseID: c2, State: "not_observed", Reason: "not_attempted", RetrievedEvidenceIDs: []string{}, Answer: "", Citations: []types.CareerEvaluationCitation{}, ReportedLatencyMS: nil},
		{CaseID: c3, State: "observed", Reason: "", RetrievedEvidenceIDs: []string{}, Answer: "", Citations: []types.CareerEvaluationCitation{}, ReportedLatencyMS: nil},
	}}, ExplicitConfirm: true, IdempotencyKey: uuid.NewString()}
	var observation types.CareerEvaluationObservationView
	decode(request(alice, "POST", path+"/observations", observed, 201)["data"], &observation)
	require.Equal(t, "manual_observation", observation.Origin)
	require.Equal(t, "user_reported_unverified", observation.ProviderVerification)
	require.Equal(t, "career-catalog-eval-v1", observation.Report.AlgorithmVersion)
	require.Len(t, observation.Report.Cases, 3)
	metrics := observation.Report.Cases[0]
	require.NotNil(t, metrics.PrecisionAtK)
	require.NotNil(t, metrics.RecallAtK)
	require.NotNil(t, metrics.ReciprocalRankAtK)
	require.EqualValues(t, 1, metrics.PrecisionAtK.Numerator)
	require.EqualValues(t, 3, metrics.PrecisionAtK.Denominator)
	require.EqualValues(t, 1, metrics.RecallAtK.Numerator)
	require.EqualValues(t, 2, metrics.RecallAtK.Denominator)
	require.EqualValues(t, 1, metrics.ReciprocalRankAtK.Numerator)
	require.EqualValues(t, 2, metrics.ReciprocalRankAtK.Denominator)
	require.Equal(t, 3, metrics.ReturnedCount)
	require.Equal(t, 1, observation.Report.Macro.EligibleCases)
	require.Nil(t, observation.Report.Cases[1].PrecisionAtK)
	require.Equal(t, "not_observed", observation.Report.Cases[1].IneligibleReason)
	require.Equal(t, "no_relevant_gold", observation.Report.Cases[2].IneligibleReason)
	require.Equal(t, "reported_unverified", observation.Report.Latency.Provenance)
	require.Equal(t, 1, observation.Report.Latency.Count)
	originalReport := encode(observation.Report)
	oid := observation.ID
	var replay types.CareerEvaluationObservationView
	decode(request(alice, "POST", path+"/observations", observed, 201)["data"], &replay)
	require.Equal(t, oid, replay.ID)
	request(bob, "GET", path+"/observations/"+oid, nil, 404)
	bad := observed
	bad.Cases = append([]types.CareerEvaluationCaseObservation{}, observed.Cases...)
	bad.Cases[0].RetrievedEvidenceIDs = []string{ids[0], ids[0]}
	bad.IdempotencyKey = uuid.NewString()
	request(alice, "POST", path+"/observations", bad, 422)
	bad.Cases[0].RetrievedEvidenceIDs = []string{uuid.NewString()}
	bad.IdempotencyKey = uuid.NewString()
	request(alice, "POST", path+"/observations", bad, 422)
	bad.Cases = bad.Cases[:2]
	bad.IdempotencyKey = uuid.NewString()
	request(alice, "POST", path+"/observations", bad, 422)
	changed := content
	changed.Title = "第二版人工标注"
	changed.Cases = append([]types.CareerEvaluationCase{}, content.Cases...)
	changed.Cases[0].RelevantEvidenceIDs = []string{ids[1]}
	edit := types.CareerEvaluationDatasetEditWrite{CareerEvaluationDatasetContent: changed, ExpectedRevision: 1, ExplicitConfirm: true, IdempotencyKey: uuid.NewString()}
	decode(request(alice, "PUT", path, edit, 200)["data"], &dataset)
	require.EqualValues(t, 2, dataset.Revision)
	decode(request(alice, "GET", path+"/observations/"+oid, nil, 200)["data"], &replay)
	require.JSONEq(t, originalReport, encode(replay.Report))
	require.EqualValues(t, 1, replay.DatasetRevision)
	request(alice, "GET", path+"?revision=1", nil, 200)
	page := request(alice, "GET", path+"/observations?limit=1&offset=0", nil, 200)["data"].(map[string]any)
	require.Len(t, page["items"].([]any), 1)
	// Delete one observation by stable key, independently of retained dataset history.
	second := observed
	second.IdempotencyKey = uuid.NewString()
	var secondView types.CareerEvaluationObservationView
	decode(request(alice, "POST", path+"/observations", second, 201)["data"], &secondView)
	deletion := types.CareerEvaluationObservationDeleteWrite{IdempotencyKey: uuid.NewString()}
	request(alice, "DELETE", path+"/observations/"+secondView.ID, deletion, 200)
	request(alice, "DELETE", path+"/observations/"+secondView.ID, deletion, 200)
	request(alice, "GET", path+"/observations/"+secondView.ID, nil, 404)
	request(alice, "POST", path+"/observations", second, 404)
	manual := create
	manual.IdempotencyKey = uuid.NewString()
	manual.Evidence = []types.CareerEvaluationEvidenceInput{}
	manual.Cases = []types.CareerEvaluationCase{{ID: uuid.NewString(), Question: "手工空来源对照", AnnotationState: "unlabeled", RelevantEvidenceIDs: []string{}, ReferenceAnswer: ""}}
	var manualView types.CareerEvaluationDatasetView
	decode(request(alice, "POST", "", manual, 201)["data"], &manualView)
	return func() {
		request(alice, "GET", path, nil, 404)
		request(alice, "GET", path+"?revision=1", nil, 404)
		request(alice, "GET", path+"/observations/"+oid, nil, 404)
		request(alice, "POST", "", create, 404)
		request(alice, "POST", path+"/observations", observed, 404)
		request(alice, "GET", "/"+manualView.ID, nil, 200)
		remove := types.CareerEvaluationDatasetDeleteWrite{ExpectedRevision: manualView.Revision, IdempotencyKey: uuid.NewString()}
		request(alice, "DELETE", "/"+manualView.ID, remove, 200)
		request(alice, "DELETE", "/"+manualView.ID, remove, 200)
		request(alice, "POST", "", manual, 404)
		assertAbsent(id)
		assertAbsent(manualView.ID)
	}
}
