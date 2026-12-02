package router

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Runs real PostgreSQL + native SyncTaskExecutor + production HTTP parser client
// + the deployed Python service on synthetic documents. Gin identities here are
// injected typed contexts, not an assertion that native browser/JWT E2E passed.
func TestCareerExtractionNativeHTTPAndPersistentTaskFlow(t *testing.T) {
	dsn, python := os.Getenv("CAREER_TEST_POSTGRES_DSN"), os.Getenv("CAREER_NATIVE_PYTHON")
	if dsn == "" || python == "" {
		t.Skip("requires isolated PostgreSQL and native Python dependencies")
	}
	schema := "career_e2e_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	dsn = careerIntegrationSchemaDSN(t, dsn, schema)
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.Exec(`CREATE SCHEMA "`+schema+`"`).Error)
	defer func() { _ = db.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error; _ = sqlDB.Close() }()
	require.NoError(t, db.Exec(`CREATE TABLE tenants(id BIGINT PRIMARY KEY,status TEXT NOT NULL,deleted_at TIMESTAMPTZ);INSERT INTO tenants VALUES(11,'active',NULL);
 CREATE TABLE users(id VARCHAR(36) PRIMARY KEY,is_active BOOLEAN,updated_at TIMESTAMPTZ,deleted_at TIMESTAMPTZ);INSERT INTO users VALUES('alice',true,CURRENT_TIMESTAMP,NULL),('bob',true,CURRENT_TIMESTAMP,NULL);
 CREATE TABLE tenant_members(id BIGINT PRIMARY KEY,user_id VARCHAR(36),tenant_id BIGINT,status TEXT,role TEXT,updated_at TIMESTAMPTZ,deleted_at TIMESTAMPTZ);INSERT INTO tenant_members VALUES(1,'alice',11,'active','owner',CURRENT_TIMESTAMP,NULL),(2,'bob',11,'active','viewer',CURRENT_TIMESTAMP,NULL);`).Error)
	for _, name := range []string{"000136_career_private_sources.up.sql", "000137_career_extractions.up.sql", "000138_career_structures.up.sql", "000139_career_matches.up.sql", "000140_career_compositions.up.sql", "000141_career_composition_boundaries.up.sql", "000142_career_composition_generations.up.sql", "000143_career_generation_intents.up.sql", "000144_career_proposal_reviews.up.sql", "000145_career_applications.up.sql", "000146_career_interview_sessions.up.sql", "000147_career_composition_generation_slots.up.sql", "000148_career_interview_generation.up.sql", "000149_career_native_private_policy.up.sql", "000151_career_roadmaps.up.sql", "000152_career_memories.up.sql", "000153_career_evaluation.up.sql", "000154_career_job_files.up.sql", "000155_career_memory_context.up.sql", "000156_career_roadmap_generation.up.sql", "000160_career_preferences_and_request_budget.up.sql", "000161_career_private_model_credentials.up.sql", "000162_career_embedding_consent.up.sql", "000163_career_private_vector_queries.up.sql", "000164_career_private_answers.up.sql", "000165_career_agent_sessions.up.sql", "000166_career_memory_projections.up.sql", "000167_career_memory_recall.up.sql", "000168_career_interview_recall_context.up.sql", "000169_career_memory_usage_policy.up.sql", "000170_career_text_rewrite.up.sql", "000171_career_evaluation_memory.up.sql", "000172_career_evaluation_runs.up.sql"} {
		sql, err := os.ReadFile(filepath.Join("../../migrations/versioned", name))
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(sql)).Error)
		// Preserve the former lazy helpers' empty rollback coverage before later
		// production migrations acquire dependencies on these objects.
		if name == "000143_career_generation_intents.up.sql" || name == "000144_career_proposal_reviews.up.sql" {
			down, readErr := os.ReadFile(filepath.Join("../../migrations/versioned", strings.TrimSuffix(name, ".up.sql")+".down.sql"))
			require.NoError(t, readErr)
			require.NoError(t, db.Exec(string(down)).Error, "empty migration rollback")
			require.NoError(t, db.Exec(string(sql)).Error)
		}
	}
	require.NoError(t, db.Exec(`INSERT INTO career_preferences(tenant_id,subject_id,revision,allow_model_transmission,allow_interview_memory,daily_model_call_limit,created_at,updated_at)
 SELECT tenant_id,'web_user:'||user_id,1,true,true,10000,clock_timestamp(),clock_timestamp() FROM tenant_members WHERE status='active'`).Error)
	root, err := filepath.Abs("../..")
	require.NoError(t, err)
	token := "synthetic-private-extraction-integration-token-not-a-secret"
	cmd := exec.Command(python, filepath.Join(root, "docreader/private_service.py"), "--host", "127.0.0.1", "--port", "0")
	cmd.Env = append(os.Environ(), "CAREER_PRIVATE_DOCREADER_TOKEN="+token, "TMPDIR="+t.TempDir())
	var logs bytes.Buffer
	cmd.Stderr = &logs
	pipe, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	defer func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-waited:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-waited
		}
		require.NotContains(t, logs.String(), token)
		require.NotContains(t, logs.String(), "SYNTHETIC CAREER QA ONLY")
	}()
	ready := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(pipe)
		if scanner.Scan() {
			ready <- scanner.Text()
		} else {
			ready <- ""
		}
	}()
	var line string
	select {
	case line = <-ready:
	case <-time.After(20 * time.Second):
		t.Fatal("private parser startup timed out")
	}
	parts := strings.Fields(line)
	require.Len(t, parts, 2)
	require.Equal(t, "CAREER_PRIVATE_READY", parts[0])
	t.Setenv("CAREER_PRIVATE_DOCREADER_ADDR", "http://127.0.0.1:"+parts[1])
	t.Setenv("CAREER_PRIVATE_DOCREADER_TOKEN", token)
	t.Setenv("CAREER_PRIVATE_DOCREADER_TRANSPORT", "httpv1")
	alice := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	bob := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "bob"})
	executor := NewSyncTaskExecutor()
	repo := repository.NewCareerExtractionRepository(db)
	svc := service.NewCareerExtractionService(repo, executor)
	executor.RegisterHandler(types.TypeCareerExtraction, svc.Handle)
	h := handler.NewCareerExtractionHandler(svc)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.GET("/extraction-capabilities", h.Capabilities)
	r.POST("/resumes/:id/versions/:version_id/extractions", h.Start)
	r.GET("/resumes/:id/versions/:version_id/extractions", h.List)
	r.POST("/jobs/:id/versions/:version_id/extractions", h.Start)
	r.GET("/jobs/:id/versions/:version_id/extractions", h.List)
	r.GET("/extractions/:run_id", h.Get)
	r.GET("/extractions/:run_id/output", h.Output)
	r.POST("/extractions/:run_id/cancel", h.Cancel)
	r.POST("/extractions/:run_id/retry", h.Retry)
	structure := handler.NewCareerStructureHandler(service.NewCareerStructureService(repository.NewCareerStructureRepository(db)))
	registerStructureIntegrationRoutes(r, structure)
	registerMatchIntegrationRoutes(r, handler.NewCareerMatchHandler(service.NewCareerMatchService(repository.NewCareerMatchRepository(db))))
	registerCompositionIntegrationRoutes(r, handler.NewCareerCompositionHandler(service.NewCareerCompositionService(repository.NewCareerCompositionRepository(db))))
	request := func(ctx context.Context, method, path, body string, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		r.ServeHTTP(response, req)
		require.Equal(t, status, response.Code, response.Body.String())
		require.Contains(t, response.Header().Get("Cache-Control"), "no-store")
		var out map[string]any
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &out))
		return out
	}
	capabilities := request(alice, "GET", "/extraction-capabilities", "", 200)["data"].(map[string]any)
	require.Equal(t, true, capabilities["ready"])
	docs := service.NewCareerDocumentService(repository.NewCareerDocumentRepository(db))
	documentHTTP := handler.NewCareerDocumentHandler(docs)
	r.POST("/jobs/files", documentHTTP.UploadJobFile)
	fixture := filepath.Join(root, "internal/infrastructure/careerparser/testdata/native_reader.py")
	for _, tc := range []struct{ kind, status, code string }{{"pdf", "succeeded", ""}, {"docx", "succeeded", ""}, {"scanned", "failed", "needs_ocr"}, {"malformed", "failed", "invalid_file"}} {
		t.Run(tc.kind, func(t *testing.T) {
			ctx, done := context.WithTimeout(context.Background(), 20*time.Second)
			defer done()
			content, e := exec.CommandContext(ctx, python, fixture, "--fixture", tc.kind).Output()
			require.NoError(t, e)
			ext := "pdf"
			if tc.kind == "docx" {
				ext = "docx"
			}
			source, e := docs.UploadResume(alice, "", types.CareerResumeUpload{Title: "SYNTHETIC QA", FileName: "synthetic." + ext, IdempotencyKey: uuid.NewString(), Content: content})
			require.NoError(t, e)
			path := "/resumes/" + source.Document.ID + "/versions/" + source.Version.ID + "/extractions"
			key := uuid.NewString()
			body := `{"idempotency_key":"` + key + `"}`
			start := request(alice, "POST", path, body, 202)["data"].(map[string]any)
			id := start["id"].(string)
			require.Equal(t, id, request(alice, "POST", path, body, 202)["data"].(map[string]any)["id"])
			var run map[string]any
			require.Eventually(t, func() bool {
				run = request(alice, "GET", "/extractions/"+id, "", 200)["data"].(map[string]any)
				return types.CareerExtractionTerminal(run["status"].(string))
			}, 15*time.Second, 50*time.Millisecond)
			require.Equal(t, tc.status, run["status"])
			require.NotContains(t, run, "markdown")
			require.NotContains(t, run, "tenant_id")
			require.NotContains(t, run, "subject_id")
			require.NotContains(t, run, "lease_token")
			request(bob, "GET", "/extractions/"+id, "", 404)
			request(bob, "GET", "/extractions/"+id+"/output", "", 404)
			request(bob, "POST", "/extractions/"+id+"/cancel", `{}`, 404)
			request(alice, "POST", path, `{"idempotency_key":"`+uuid.NewString()+`"}`, 409)
			var exportDelete func()
			if tc.status == "succeeded" {
				out := request(alice, "GET", "/extractions/"+id+"/output", "", 200)["data"].(map[string]any)
				require.Contains(t, out["markdown"], "SYNTHETIC CAREER QA ONLY")
				exportDelete = exerciseSourceTextHTTP(t, db, alice, bob, id, out["markdown"].(string), func() {
					require.NoError(t, docs.Delete(alice, types.CareerResume, source.Document.ID, source.Document.Revision))
				})
				blocks := out["source_blocks"].([]any)
				require.NotEmpty(t, blocks)
				for _, b := range blocks {
					block := b.(map[string]any)
					require.Contains(t, block, "start")
					require.Equal(t, source.Version.SHA256, block["locator"].(map[string]any)["source_hash"])
				}
				request(alice, "POST", "/extractions/"+id+"/cancel", `{}`, 409)
				exerciseStructureHTTP(t, request, alice, bob, source.Document.ID, source.Version.ID, &id, source.Version.SHA256)
				exerciseMatchHTTP(t, db, request, docs, alice, bob, source.Document.ID, source.Version.ID, id)
				jdCtx, jdCancel := context.WithTimeout(context.Background(), 10*time.Second)
				jdContent, jdErr := exec.CommandContext(jdCtx, python, filepath.Join(root, "internal/router/testdata/career_jd_fixture.py"), ext).Output()
				jdCancel()
				require.NoError(t, jdErr)
				exerciseJobFileNativeHTTP(t, r, db, request, docs, alice, bob, ext, jdContent, source.Document.ID, source.Version.ID, id)
			} else {
				require.Equal(t, tc.code, run["error"].(map[string]any)["code"])
				require.Equal(t, false, run["error"].(map[string]any)["retryable"])
				request(alice, "GET", "/extractions/"+id+"/output", "", 409)
			}
			request(alice, "POST", "/extractions/"+id+"/retry", `{"idempotency_key":"`+uuid.NewString()+`"}`, 409)
			taskPayload, _ := json.Marshal(map[string]string{"run_id": id})
			require.NoError(t, svc.Handle(context.Background(), asynq.NewTask(types.TypeCareerExtraction, taskPayload))) // terminal queue replay no-op
			require.EqualValues(t, 1, request(alice, "GET", path, "", 200)["total"])
			if exportDelete != nil {
				exportDelete()
			} else {
				require.NoError(t, docs.Delete(alice, types.CareerResume, source.Document.ID, source.Document.Revision))
			}
			request(alice, "GET", "/extractions/"+id, "", 404)
			request(alice, "GET", "/extractions/"+id+"/output", "", 404)
			request(alice, "POST", path, body, 404)
			var count int64
			require.NoError(t, db.Model(&types.CareerExtractionOutput{}).Where("run_id=?", id).Count(&count).Error)
			require.Zero(t, count)
			t.Log(fmt.Sprintf("actual persisted private %s task status=%s; cascade deletion verified", tc.kind, tc.status))
		})
	}
	t.Run("manual JD exact source structured review", func(t *testing.T) {
		source, e := docs.WriteJob(alice, "", types.CareerJobWrite{Title: "Synthetic JD", Text: "岗位要求\n- Java or Python\n- 不要求工作经验", IdempotencyKey: uuid.NewString()})
		require.NoError(t, e)
		exerciseStructureHTTP(t, request, alice, bob, source.Document.ID, source.Version.ID, nil, source.Version.SHA256)
		require.NoError(t, docs.Delete(alice, types.CareerJob, source.Document.ID, source.Document.Revision))
	})
	t.Run("durable enqueue failure cancel retry and restart recovery", func(t *testing.T) {
		content, e := exec.Command(python, fixture, "--fixture", "pdf").Output()
		require.NoError(t, e)
		source, e := docs.UploadResume(alice, "", types.CareerResumeUpload{Title: "SYNTHETIC RECOVERY", FileName: "recovery.pdf", IdempotencyKey: uuid.NewString(), Content: content})
		require.NoError(t, e)
		stopped := service.NewCareerExtractionService(repo, careerFailingEnqueuer{})
		initial, e := stopped.Start(alice, source.Document.ID, source.Version.ID, types.CareerExtractionWrite{IdempotencyKey: uuid.NewString()})
		require.NoError(t, e)
		require.Equal(t, types.CareerExtractionQueued, initial.Status)
		cancelled, e := stopped.Cancel(alice, initial.ID)
		require.NoError(t, e)
		require.Equal(t, types.CareerExtractionCancelled, cancelled.Status)
		require.True(t, cancelled.Error.Retryable)
		repeat, e := stopped.Cancel(alice, initial.ID)
		require.NoError(t, e)
		require.Equal(t, cancelled.ID, repeat.ID)
		retried, e := stopped.Retry(alice, initial.ID, types.CareerExtractionWrite{IdempotencyKey: uuid.NewString()})
		require.NoError(t, e)
		require.Equal(t, 2, retried.Attempt)
		require.Equal(t, initial.ID, *retried.ParentRunID)
		// A new service instance reads the existing outbox, not an in-memory request.
		recovered := service.NewCareerExtractionService(repo, executor)
		require.NoError(t, recovered.Reconcile(context.Background()))
		require.Eventually(t, func() bool {
			run, e := recovered.Get(alice, retried.ID)
			return e == nil && run.Status == types.CareerExtractionSucceeded
		}, 15*time.Second, 50*time.Millisecond)
		old, e := recovered.Get(alice, initial.ID)
		require.NoError(t, e)
		require.Equal(t, types.CareerExtractionCancelled, old.Status)
		require.NoError(t, docs.Delete(alice, types.CareerResume, source.Document.ID, source.Document.Revision))
		_, e = recovered.Get(alice, retried.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	})

}

// A cancelled native transport/worker may retire its SQL connection. Session
// SET does not survive replacement, so every pool connection must receive the
// fixture namespace through its startup parameters, including URL-form DSNs.
func careerIntegrationSchemaDSN(t *testing.T, dsn, schema string) string {
	t.Helper()
	if strings.Contains(dsn, "://") {
		u, e := url.Parse(dsn)
		require.NoError(t, e)
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		return u.String()
	}
	return dsn + " search_path=" + schema
}

func TestCareerIntegrationPostgresReconnectKeepsNamespace(t *testing.T) {
	dsn := os.Getenv("CAREER_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	schema := "career_reconnect_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	db, e := gorm.Open(postgres.Open(careerIntegrationSchemaDSN(t, dsn, schema)), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, e)
	pool, e := db.DB()
	require.NoError(t, e)
	pool.SetMaxOpenConns(1)
	require.NoError(t, db.Exec("CREATE SCHEMA "+schema).Error)
	t.Cleanup(func() {
		require.NoError(t, db.Exec("DROP SCHEMA "+schema+" CASCADE").Error)
		require.NoError(t, pool.Close())
	})
	require.NoError(t, db.Exec("CREATE TABLE reconnect_probe(value INTEGER); INSERT INTO reconnect_probe VALUES(7)").Error)
	var before, after int
	require.NoError(t, db.Raw("SELECT pg_backend_pid()").Scan(&before).Error)
	pool.SetConnMaxLifetime(time.Nanosecond)
	require.NoError(t, db.Raw("SELECT pg_backend_pid()").Scan(&after).Error)
	pool.SetConnMaxLifetime(0)
	require.NotEqual(t, before, after, "must actually replace the backend connection")
	var value int
	require.NoError(t, db.Raw("SELECT value FROM reconnect_probe").Scan(&value).Error)
	require.Equal(t, 7, value)
}

type careerFailingEnqueuer struct{}

func (careerFailingEnqueuer) Enqueue(*asynq.Task, ...asynq.Option) (*asynq.TaskInfo, error) {
	return nil, fmt.Errorf("synthetic queue unavailable")
}
