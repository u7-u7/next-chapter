package router

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Reuses the native router tests' isolated schema / typed identity pattern, but
// needs only PostgreSQL and migrations 136 (owner lock) / 145. No parser, model, Redis, or network
// service is started. This is real storage+HTTP, not JWT/browser authentication.
func TestCareerApplicationsPostgresHTTPFlow(t *testing.T) {
	dsn := os.Getenv("CAREER_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, e)
	sqlDB, e := db.DB()
	require.NoError(t, e)
	sqlDB.SetMaxOpenConns(1)
	schema := "career_apps_http_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, db.Exec(`CREATE SCHEMA "`+schema+`"`).Error)
	defer func() { _ = db.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error; _ = sqlDB.Close() }()
	require.NoError(t, db.Exec(`SET search_path TO "`+schema+`"`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE tenants(id BIGINT PRIMARY KEY,status TEXT NOT NULL,deleted_at TIMESTAMPTZ);
 INSERT INTO tenants VALUES(11,'active',NULL),(12,'active',NULL);
 CREATE TABLE users(id VARCHAR(36) PRIMARY KEY,is_active BOOLEAN,updated_at TIMESTAMPTZ,deleted_at TIMESTAMPTZ);
 INSERT INTO users VALUES('alice',true,CURRENT_TIMESTAMP,NULL),('bob',true,CURRENT_TIMESTAMP,NULL);
 CREATE TABLE tenant_members(id BIGINT PRIMARY KEY,user_id VARCHAR(36),tenant_id BIGINT,status TEXT,role TEXT,updated_at TIMESTAMPTZ,deleted_at TIMESTAMPTZ);
 INSERT INTO tenant_members VALUES(1,'alice',11,'active','owner',CURRENT_TIMESTAMP,NULL),(2,'bob',11,'active','viewer',CURRENT_TIMESTAMP,NULL),(3,'alice',12,'active','owner',CURRENT_TIMESTAMP,NULL);`).Error)
	// The application repository reuses structureLock, whose serialized owner
	// row is career_source_quotas from migration 136. Install the real dependency,
	// not a hand-written lookalike, without invoking any document/parser workflow.
	for _, name := range []string{"000136_career_private_sources.up.sql", "000145_career_applications.up.sql"} {
		migration, err := os.ReadFile(filepath.Join("../../migrations/versioned", name))
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(migration)).Error)
	}
	require.True(t, db.Migrator().HasTable(&types.CareerSourceQuota{}), "owner locking requires migration 136")
	identity := func(tenant uint64, user string) context.Context {
		return types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, tenant), types.Principal{Type: types.PrincipalWebUser, ID: user})
	}
	alice, bob, otherTenant := identity(11, "alice"), identity(11, "bob"), identity(12, "alice")
	enabled := true
	makeRouter := func() *gin.Engine {
		r := gin.New()
		r.ContextWithFallback = true
		r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler(), middleware.NewAPIKeyRouteAuthorizer().Middleware())
		RegisterCareerApplicationRoutes(r.Group("/api/v1"), handler.NewCareerApplicationHandler(service.NewCareerApplicationService(repository.NewCareerApplicationRepository(db))), &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
		return r
	}
	gin.SetMode(gin.TestMode)
	r := makeRouter()
	encode := func(v any) string { raw, e := json.Marshal(v); require.NoError(t, e); return string(raw) }
	request := func(ctx context.Context, method, path string, input any, status int) map[string]any {
		t.Helper()
		body := ""
		if input != nil {
			body = encode(input)
		}
		req := httptest.NewRequest(method, "/api/v1/career/applications"+path, strings.NewReader(body)).WithContext(ctx)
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
	create := map[string]any{"company": "SYNTHETIC_PRIVATE公司", "role": "手动岗位", "stage": "saved", "notes": "SYNTHETIC_PRIVATE备注", "applied_at": "2026-10-30T08:00:00.123456789+08:00", "idempotency_key": uuid.NewString()}
	initial := request(alice, "POST", "", create, 201)["data"].(map[string]any)
	var ownerLocks int64
	require.NoError(t, db.Model(&types.CareerSourceQuota{}).Where("tenant_id=? AND subject_id=?", 11, "web_user:alice").Count(&ownerLocks).Error)
	require.EqualValues(t, 1, ownerLocks, "production owner lock row must be acquired")
	id := initial["id"].(string)
	path := "/" + id
	require.EqualValues(t, 1, initial["revision"])
	require.Equal(t, "2026-10-30T00:00:00.123456Z", initial["applied_at"])
	same := request(alice, "POST", "", create, 201)["data"]
	require.JSONEq(t, encode(initial), encode(same))
	changed := map[string]any{}
	for k, v := range create {
		changed[k] = v
	}
	changed["role"] = "different"
	request(alice, "POST", "", changed, 409)
	// Reconstruct all runtime objects: data survives router/service lifecycle.
	r = makeRouter()
	require.JSONEq(t, encode(initial), encode(request(alice, "GET", path, nil, 200)["data"]))
	list := request(alice, "GET", "?stage=saved&limit=1&offset=0", nil, 200)
	require.EqualValues(t, 1, list["total"])
	require.Len(t, list["data"], 1)
	require.EqualValues(t, 0, request(alice, "GET", "?stage=offer", nil, 200)["total"])
	require.Len(t, request(alice, "GET", "?stage=saved&limit=1&offset=1", nil, 200)["data"], 0)
	update := map[string]any{"company": create["company"], "role": create["role"], "stage": "interview", "city": "", "notes": create["notes"], "applied_at": create["applied_at"], "expected_revision": 1}
	updated := request(alice, "PUT", path, update, 200)["data"].(map[string]any)
	require.EqualValues(t, 2, updated["revision"])
	request(alice, "PUT", path, update, 409)
	update["stage"] = "saved"
	update["expected_revision"] = 2
	request(alice, "PUT", path, update, 200) // explicit backwards correction is legitimate
	require.EqualValues(t, 1, request(alice, "GET", "?stage=saved", nil, 200)["total"])
	require.EqualValues(t, 0, request(alice, "GET", "?stage=interview", nil, 200)["total"])
	for _, ctx := range []context.Context{bob, otherTenant} {
		request(ctx, "GET", path, nil, 404)
		request(ctx, "PUT", path, update, 404)
		request(ctx, "DELETE", path, map[string]any{"expected_revision": 3}, 404)
		require.EqualValues(t, 0, request(ctx, "GET", "", nil, 200)["total"])
	}
	request(context.Background(), "GET", path, nil, 401)
	machine := types.WithTenantAPIKeyScope(alice, types.TenantAPIKeyScope{FullAccess: true})
	request(machine, "GET", path, nil, 403)
	bad := map[string]any{"company": "SYNTHETIC_PRIVATE", "role": "x", "stage": "saved", "owner": "other", "idempotency_key": uuid.NewString()}
	request(alice, "POST", "", bad, 422)
	itemBodies := []map[string]any{
		{"kind": "interview", "title": "SYNTHETIC_PRIVATE面试", "notes": "", "interview": map[string]any{"starts_at": "2026-11-01T08:00:00.123456789+08:00", "ends_at": "2026-11-01T09:00:00+08:00", "timezone": "Asia/Shanghai", "location": "合成", "status": "scheduled"}},
		{"kind": "offer", "title": "合成Offer", "offer": map[string]any{"details": "SYNTHETIC_PRIVATE条款", "deadline": "2026-11-02T12:00:00+08:00", "status": "pending"}},
		{"kind": "todo", "title": "合成待办", "todo": map[string]any{"due_at": "2026-11-03T12:00:00+08:00", "status": "open"}},
	}
	for _, body := range itemBodies {
		body["idempotency_key"] = uuid.NewString()
		item := request(alice, "POST", path+"/items", body, 201)["data"].(map[string]any)
		itemPath := path + "/items/" + item["id"].(string)
		require.JSONEq(t, encode(item), encode(request(alice, "GET", itemPath, nil, 200)["data"]))
		require.JSONEq(t, encode(item), encode(request(alice, "POST", path+"/items", body, 201)["data"]))
		kind := body["kind"].(string)
		nested := item[kind].(map[string]any)
		switch kind {
		case "interview":
			require.Equal(t, "2026-11-01T00:00:00.123456Z", nested["starts_at"])
			require.Equal(t, "Asia/Shanghai", nested["timezone"])
		case "offer":
			require.Equal(t, "2026-11-02T04:00:00Z", nested["deadline"])
		case "todo":
			require.Equal(t, "2026-11-03T04:00:00Z", nested["due_at"])
		}
		for _, ctx := range []context.Context{bob, otherTenant} {
			request(ctx, "GET", itemPath, nil, 404)
		}
		edit := map[string]any{}
		for k, v := range body {
			if k != "idempotency_key" {
				edit[k] = v
			}
		}
		edit["expected_revision"] = 1
		edit["title"] = "修正"
		next := request(alice, "PUT", itemPath, edit, 200)["data"].(map[string]any)
		require.EqualValues(t, 2, next["revision"])
		request(alice, "PUT", itemPath, edit, 409)
		request(alice, "DELETE", itemPath, map[string]any{"expected_revision": 1}, 409)
		request(alice, "DELETE", itemPath, map[string]any{"expected_revision": 2}, 200)
		request(alice, "GET", itemPath, nil, 404)
		request(alice, "POST", path+"/items", body, 404) // tombstone prevents recreation
	}
	require.EqualValues(t, 0, request(alice, "GET", path+"/items?limit=1&offset=0", nil, 200)["total"])
	history := request(alice, "GET", path+"/history?limit=100", nil, 200)
	require.GreaterOrEqual(t, int(history["total"].(float64)), 12)
	require.NotContains(t, encode(history), "SYNTHETIC_PRIVATE")
	// Revoke after earlier successful requests; stale identity is not permission.
	require.NoError(t, db.Exec("UPDATE tenant_members SET status='inactive' WHERE id=1").Error)
	request(alice, "GET", path, nil, 403)
	request(alice, "PUT", path, update, 403)
	request(alice, "GET", path+"/history", nil, 403)
	require.NoError(t, db.Exec("UPDATE tenant_members SET status='active' WHERE id=1").Error)
	request(alice, "DELETE", path, map[string]any{"expected_revision": 2}, 409)
	request(alice, "DELETE", path, map[string]any{"expected_revision": 3}, 200)
	request(alice, "GET", path, nil, 404)
	request(alice, "POST", "", create, 404)
	require.EqualValues(t, 0, request(alice, "GET", "", nil, 200)["total"])
	var count int64
	require.NoError(t, db.Table("career_application_events").Count(&count).Error)
	require.Zero(t, count)
}

func TestCareerApplicationsProductionRouterRegistration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("LOCAL_STORAGE_BASE_DIR", t.TempDir())
	t.Setenv("WEKNORA_WEB_DIR", "")
	// Match the existing production-router construction fixture. No request is
	// served, no service operation or external connection is performed.
	r := NewRouter(RouterParams{Config: &config.Config{}, SystemHandler: &handler.SystemHandler{}, MCPServer: &mcpserver.Server{}, MCPEndpointService: &stubMCPEndpointServiceForRoutes{}, CareerApplicationHandler: &handler.CareerApplicationHandler{}})
	routes := map[string]bool{}
	for _, route := range r.Routes() {
		routes[route.Method+" "+route.Path] = true
	}
	for _, route := range []string{
		"GET /api/v1/career/applications", "POST /api/v1/career/applications",
		"GET /api/v1/career/applications/:application_id", "PUT /api/v1/career/applications/:application_id", "DELETE /api/v1/career/applications/:application_id",
		"GET /api/v1/career/applications/:application_id/items", "POST /api/v1/career/applications/:application_id/items",
		"GET /api/v1/career/applications/:application_id/items/:item_id", "PUT /api/v1/career/applications/:application_id/items/:item_id", "DELETE /api/v1/career/applications/:application_id/items/:item_id",
		"GET /api/v1/career/applications/:application_id/history",
	} {
		require.True(t, routes[route], route)
	}
}
