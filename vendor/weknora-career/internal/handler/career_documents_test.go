package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func careerDocumentsHTTP(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "documents-http.db")), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.CareerDocument{}, &types.CareerDocumentVersion{}, &types.CareerSourceBlob{}, &types.CareerDocumentReceipt{}, &types.CareerSourceQuota{}))
	careerSeedHTTPAccess(t, db)
	h := NewCareerDocumentHandler(service.NewCareerDocumentService(repository.NewCareerDocumentRepository(db)))
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) { c.Writer.Header().Add("Vary", "Origin"); c.Next() })
	r.GET("/resumes", h.List)
	r.POST("/resumes", h.UploadResume)
	r.GET("/resumes/:id", h.Get)
	r.DELETE("/resumes/:id", h.Delete)
	r.POST("/resumes/:id/versions", h.UploadResume)
	r.GET("/resumes/:id/versions/:version_id/download", h.Download)
	r.GET("/jobs", h.List)
	r.POST("/jobs", h.WriteJob)
	r.POST("/jobs/files", h.UploadJobFile)
	r.POST("/jobs/:id/file-versions", h.UploadJobFile)
	r.GET("/jobs/:id/versions/:version_id/download", h.Download)
	r.GET("/jobs/:id", h.Get)
	r.PUT("/jobs/:id", h.WriteJob)
	r.DELETE("/jobs/:id", h.Delete)
	return r, db
}
func sourceUpload(t *testing.T, r *gin.Engine, ctx context.Context, path, fileName string, content []byte, fields [][2]string, status int) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if fileName != "" {
		part, err := w.CreateFormFile("file", fileName)
		require.NoError(t, err)
		_, err = part.Write(content)
		require.NoError(t, err)
	}
	for _, field := range fields {
		require.NoError(t, w.WriteField(field[0], field[1]))
	}
	require.NoError(t, w.Close())
	request := httptest.NewRequest("POST", path, &body).WithContext(ctx)
	request.Header.Set("Content-Type", w.FormDataContentType())
	response := httptest.NewRecorder()
	r.ServeHTTP(response, request)
	require.Equal(t, status, response.Code, response.Body.String())
	require.Contains(t, response.Header().Get("Cache-Control"), "no-store")
	return response
}
func sourceResponse(t *testing.T, response *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var value map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &value))
	return value["data"].(map[string]any)
}
func TestCareerDocumentsHTTPResumeLifecycle(t *testing.T) {
	r, db := careerDocumentsHTTP(t)
	alice := careerHTTPContext(11, "alice")
	bob := careerHTTPContext(11, "bob")
	other := careerHTTPContext(12, "alice")
	key := uuid.NewString()
	fields := [][2]string{{"title", "合成简历"}, {"idempotency_key", key}}
	// Upload validation is not a parser success: this synthetic PDF header remains not_started.
	content := []byte("%PDF-1.7\nsynthetic upload bytes\n%%EOF")
	created := sourceResponse(t, sourceUpload(t, r, alice, "/resumes", "简历.pdf", content, fields, 201))
	doc := created["document"].(map[string]any)
	version := created["version"].(map[string]any)
	id := doc["id"].(string)
	vid := version["id"].(string)
	require.Equal(t, "not_started", version["extraction_status"])
	require.Nil(t, version["extracted_text"])
	require.Nil(t, version["parser_id"])
	require.NotContains(t, doc, "tenant_id")
	require.NotContains(t, version, "subject_id")
	require.NotContains(t, version, "content")
	replay := sourceResponse(t, sourceUpload(t, r, alice, "/resumes", "简历.pdf", content, fields, 200))
	require.Equal(t, true, replay["replayed"])
	careerHTTPRequest(t, r, alice, "GET", "/jobs/"+id, "", 404)
	careerHTTPRequest(t, r, alice, "DELETE", "/jobs/"+id+"?expected_revision=1", "", 404)
	careerHTTPRequest(t, r, alice, "GET", "/resumes/"+id+"/versions/"+uuid.NewString()+"/download", "", 404)
	path := "/resumes/" + id + "/versions/" + vid + "/download"
	for _, ctx := range []context.Context{bob, other} {
		careerHTTPRequest(t, r, ctx, "GET", "/resumes/"+id, "", 404)
		careerHTTPRequest(t, r, ctx, "GET", path, "", 404)
		careerHTTPRequest(t, r, ctx, "DELETE", "/resumes/"+id+"?expected_revision=1", "", 404)
		require.EqualValues(t, 0, careerHTTPRequest(t, r, ctx, "GET", "/resumes", "", 200)["total"])
	}
	request := httptest.NewRequest("GET", path, nil).WithContext(alice)
	response := httptest.NewRecorder()
	r.ServeHTTP(response, request)
	require.Equal(t, 200, response.Code)
	require.Equal(t, content, response.Body.Bytes())
	require.Equal(t, "application/pdf", response.Header().Get("Content-Type"))
	require.Contains(t, response.Header().Get("Content-Disposition"), "attachment")
	require.Equal(t, "nosniff", response.Header().Get("X-Content-Type-Options"))
	require.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
	require.Contains(t, strings.Join(response.Header().Values("Vary"), ","), "Authorization")
	require.Contains(t, strings.Join(response.Header().Values("Vary"), ","), "Origin")
	next := [][2]string{{"title", "第二版"}, {"idempotency_key", uuid.NewString()}, {"expected_revision", "1"}}
	updated := sourceResponse(t, sourceUpload(t, r, alice, "/resumes/"+id+"/versions", "source.pdf", content, next, 201))
	require.EqualValues(t, 2, updated["document"].(map[string]any)["revision"])
	stale := [][2]string{{"title", "旧草稿"}, {"idempotency_key", uuid.NewString()}, {"expected_revision", "1"}}
	sourceUpload(t, r, alice, "/resumes/"+id+"/versions", "source.pdf", content, stale, 409)
	require.Len(t, careerHTTPRequest(t, r, alice, "GET", "/resumes/"+id, "", 200)["data"].(map[string]any)["versions"], 2)
	careerHTTPRequest(t, r, alice, "DELETE", "/resumes/"+id+"?expected_revision=1", "", 409)
	careerHTTPRequest(t, r, alice, "DELETE", "/resumes/"+id+"?expected_revision=2", "", 200)
	careerHTTPRequest(t, r, alice, "GET", path, "", 404)
	sourceUpload(t, r, alice, "/resumes", "简历.pdf", content, fields, 404)
	var n int64
	require.NoError(t, db.Model(&types.CareerSourceBlob{}).Count(&n).Error)
	require.Zero(t, n)
}
func TestCareerDocumentsHTTPManualJobsAndStrictInput(t *testing.T) {
	r, _ := careerDocumentsHTTP(t)
	ctx := careerHTTPContext(11, "alice")
	key := uuid.NewString()
	input := map[string]any{"title": "后端工程师", "company": "合成公司", "location": "上海", "text": "仅用户提供的 JD 原文，非模型结构化结果。", "idempotency_key": key}
	body, _ := json.Marshal(input)
	result := careerHTTPRequest(t, r, ctx, "POST", "/jobs", string(body), 201)["data"].(map[string]any)
	doc := result["document"].(map[string]any)
	id := doc["id"].(string)
	version := result["version"].(map[string]any)
	require.Equal(t, "provided", version["extraction_status"])
	require.Equal(t, input["text"], version["extracted_text"])
	replay := careerHTTPRequest(t, r, ctx, "POST", "/jobs", string(body), 200)["data"].(map[string]any)
	require.Equal(t, true, replay["replayed"])
	input["expected_revision"] = 1
	input["idempotency_key"] = uuid.NewString()
	input["text"] = "第二版 JD 原文"
	body, _ = json.Marshal(input)
	updated := careerHTTPRequest(t, r, ctx, "PUT", "/jobs/"+id, string(body), 200)["data"].(map[string]any)
	require.EqualValues(t, 2, updated["document"].(map[string]any)["revision"])
	for _, other := range []context.Context{careerHTTPContext(11, "bob"), careerHTTPContext(12, "alice")} {
		careerHTTPRequest(t, r, other, "GET", "/jobs/"+id, "", 404)
		careerHTTPRequest(t, r, other, "PUT", "/jobs/"+id, string(body), 404)
		careerHTTPRequest(t, r, other, "DELETE", "/jobs/"+id+"?expected_revision=2", "", 404)
	}
	for i, bad := range []string{`null`, `[]`, `{}`, `{"title":"a","text":"b","idempotency_key":"bad"}`, `{"title":"a","text":"b","tenant_id":11}`, `{"title":"a","text":"b","subject_id":"web_user:bob"}`, `{"owner_id":"bob"}`, strings.Repeat(" ", 128*1024) + `{}`} {
		t.Run(fmt.Sprint(i), func(t *testing.T) { careerHTTPRequest(t, r, ctx, "POST", "/jobs", bad, 400) })
	}
	long := map[string]any{"title": "合成", "text": strings.Repeat("字", 20000), "company": "", "location": "", "idempotency_key": uuid.NewString()}
	body, _ = json.Marshal(long)
	careerHTTPRequest(t, r, ctx, "POST", "/jobs", string(body), 201)
	long["text"] = strings.Repeat("字", 20001)
	body, _ = json.Marshal(long)
	careerHTTPRequest(t, r, ctx, "POST", "/jobs", string(body), 400)
	for _, query := range []string{"?limit=0", "?limit=101", "?offset=-1", "?limit=1&limit=2"} {
		careerHTTPRequest(t, r, ctx, "GET", "/jobs"+query, "", 400)
	}
}
func TestCareerDocumentsHTTPUploadErrorsAndUnavailable(t *testing.T) {
	r, db := careerDocumentsHTTP(t)
	ctx := careerHTTPContext(11, "alice")
	fields := [][2]string{{"title", "合成"}, {"idempotency_key", uuid.NewString()}}
	for _, name := range []string{"../secret.pdf", `C:\secret.pdf`, "name.txt", "name.pdf "} {
		sourceUpload(t, r, ctx, "/resumes", name, []byte("%PDF-1.7"), fields, 400)
	}
	for _, content := range [][]byte{nil, []byte("not a PDF"), bytes.Repeat([]byte("a"), types.CareerMaxSourceBytes+1)} {
		sourceUpload(t, r, ctx, "/resumes", "file.pdf", content, fields, 400)
	}
	sourceUpload(t, r, ctx, "/resumes", "file.docx", []byte("not zip"), fields, 400)
	for _, extra := range [][2]string{{"file", "duplicate-file"}, {"owner_id", "bob"}, {"tenant_id", "11"}, {"title", "duplicate"}, {"expected_revision", "1"}} {
		sourceUpload(t, r, ctx, "/resumes", "file.pdf", []byte("%PDF-1.7"), append(append([][2]string{}, fields...), extra), 400)
	}
	sourceUpload(t, r, context.Background(), "/resumes", "file.pdf", []byte("%PDF-1.7"), fields, 401)
	machine := types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalAPITenant, ID: "key"})
	sourceUpload(t, r, machine, "/resumes", "file.pdf", []byte("%PDF-1.7"), fields, 403)
	require.NoError(t, db.Migrator().DropTable(&types.CareerDocument{}))
	careerHTTPRequest(t, r, ctx, "GET", "/resumes", "", 503)
	sourceUpload(t, r, ctx, "/resumes", "file.pdf", []byte("%PDF-1.7"), fields, 503)
}
