package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func careerHTTPFixture(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "career-http.db")), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&types.CareerProfile{}, &types.CareerGoal{}))
	careerSeedHTTPAccess(t, db)
	h := NewCareerHandler(service.NewCareerService(repository.NewCareerRepository(db)))
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.GET("/capabilities", h.Capabilities)
	r.GET("/profile", h.GetProfile)
	r.PUT("/profile", h.PutProfile)
	r.GET("/goals", h.ListGoals)
	r.POST("/goals", h.CreateGoal)
	r.PUT("/goals/:id", h.UpdateGoal)
	r.DELETE("/goals/:id", h.DeleteGoal)
	r.GET("/dashboard", h.Dashboard)
	return r, db
}

// Auth middleware is tested upstream. These tests install its typed request
// context, then exercise the real handler -> service -> persisted repository.
func careerHTTPRequest(t *testing.T, r *gin.Engine, ctx context.Context, method, path, body string, status int) map[string]any {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if ctx != nil {
		request = request.WithContext(ctx)
	}
	response := httptest.NewRecorder()
	r.ServeHTTP(response, request)
	require.Equal(t, status, response.Code, response.Body.String())
	var result map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	return result
}
func careerHTTPContext(tenant uint64, subject string) context.Context {
	return types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, tenant), types.Principal{Type: types.PrincipalWebUser, ID: subject})
}
func careerHTTPErrorCode(t *testing.T, value map[string]any, code int) {
	t.Helper()
	require.Equal(t, false, value["success"])
	require.EqualValues(t, code, value["error"].(map[string]any)["code"])
}

func TestCareerHTTPCRUDConflictAndIsolation(t *testing.T) {
	r, _ := careerHTTPFixture(t)
	alice := careerHTTPContext(1, "alice")
	bob := careerHTTPContext(1, "bob")
	other := careerHTTPContext(2, "alice")
	result := careerHTTPRequest(t, r, alice, "GET", "/profile", "", 200)
	require.Nil(t, result["data"])
	result = careerHTTPRequest(t, r, alice, "GET", "/goals", "", 200)
	require.Empty(t, result["data"])
	require.EqualValues(t, 0, result["total"])
	profile := `{"expected_revision":0,"display_name":" Alice ","education_level":"","graduation_year":null,"city":"","experience_summary":"","skills":[" Go "],"preferred_locations":[]}`
	result = careerHTTPRequest(t, r, alice, "PUT", "/profile", profile, 200)
	p := result["data"].(map[string]any)
	require.Equal(t, "Alice", p["display_name"])
	require.EqualValues(t, 1, p["revision"])
	require.NotContains(t, p, "tenant_id")
	require.NotContains(t, p, "subject_id")
	careerHTTPErrorCode(t, careerHTTPRequest(t, r, alice, "PUT", "/profile", profile, 409), 1005)
	goal := `{"title":" Goal ","target_role":" Engineer ","target_date":"2028-02-29","priority":"high","status":"active","notes":""}`
	result = careerHTTPRequest(t, r, alice, "POST", "/goals", goal, 201)
	id := result["data"].(map[string]any)["id"].(string)
	update := strings.TrimSuffix(goal, "}") + `,"expected_revision":1}`
	for _, ctx := range []context.Context{bob, other} {
		require.Nil(t, careerHTTPRequest(t, r, ctx, "GET", "/profile", "", 200)["data"])
		require.EqualValues(t, 0, careerHTTPRequest(t, r, ctx, "GET", "/goals", "", 200)["total"])
		careerHTTPErrorCode(t, careerHTTPRequest(t, r, ctx, "PUT", "/goals/"+id, update, 404), 1003)
		careerHTTPErrorCode(t, careerHTTPRequest(t, r, ctx, "DELETE", "/goals/"+id+"?expected_revision=1", "", 404), 1003)
	}
	result = careerHTTPRequest(t, r, alice, "PUT", "/goals/"+id, update, 200)
	require.EqualValues(t, 2, result["data"].(map[string]any)["revision"])
	careerHTTPErrorCode(t, careerHTTPRequest(t, r, alice, "PUT", "/goals/"+id, update, 409), 1005)
	careerHTTPErrorCode(t, careerHTTPRequest(t, r, alice, "DELETE", "/goals/"+id+"?expected_revision=1", "", 409), 1005)
	dashboard := careerHTTPRequest(t, r, alice, "GET", "/dashboard", "", 200)["data"].(map[string]any)
	require.Equal(t, true, dashboard["profile_exists"])
	require.EqualValues(t, 1, dashboard["goal_count"])
	require.EqualValues(t, 1, dashboard["active_goal_count"])
	for _, key := range []string{"resume_count", "application_count", "completed_interview_count", "learning_checkin_count"} {
		require.Contains(t, dashboard, key)
		require.Nil(t, dashboard[key])
	}
	result = careerHTTPRequest(t, r, alice, "DELETE", "/goals/"+id+"?expected_revision=2", "", 200)
	require.Equal(t, map[string]any{"success": true}, result)
	careerHTTPErrorCode(t, careerHTTPRequest(t, r, alice, "DELETE", "/goals/"+id+"?expected_revision=2", "", 404), 1003)
}

func TestCareerHTTPStrictJSONPagingAndUnavailable(t *testing.T) {
	r, db := careerHTTPFixture(t)
	ctx := careerHTTPContext(1, "alice")
	invalidBodies := []string{"", `null`, `[]`, `{"expected_revision":0`, `{"expected_revision":0} {}`, `{"expected_revision":0,"tenant_id":123}`, `{"expected_revision":0,"subject_id":"web_user:other"}`, `{"expected_revision":0,"owner_id":"other"}`, `{"expected_revision":0,"unknown":"secret text"}`, `{"expected_revision":0,"display_name":123}`, `{"display_name":"revision absent"}`, `{"expected_revision":null}`, `{"expected_revision":0,"display_name":"` + strings.Repeat("a", 65536) + `"}`, string([]byte{'{', '"', 0xff, '"', ':', '0', '}'})}
	for i, body := range invalidBodies {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			result := careerHTTPRequest(t, r, ctx, "PUT", "/profile", body, 400)
			careerHTTPErrorCode(t, result, 1010)
			serialized, _ := json.Marshal(result)
			require.False(t, bytes.Contains(serialized, []byte("secret text")))
		})
	}
	for _, query := range []string{"limit=0", "limit=101", "limit=abc", "offset=-1", "offset=10001", "offset=", "limit=1&limit=2", "limit=9223372036854775808"} {
		careerHTTPErrorCode(t, careerHTTPRequest(t, r, ctx, "GET", "/goals?"+query, "", 400), 1010)
	}
	for _, query := range []string{"", "?expected_revision=0", "?expected_revision=abc", "?expected_revision=1&expected_revision=2"} {
		careerHTTPErrorCode(t, careerHTTPRequest(t, r, ctx, "DELETE", "/goals/00000000-0000-0000-0000-000000000001"+query, "", 400), 1010)
	}
	careerHTTPErrorCode(t, careerHTTPRequest(t, r, nil, "GET", "/dashboard", "", 401), 1001)
	machine := types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalAPITenant, ID: "key"})
	for _, path := range []string{"/profile", "/goals", "/dashboard", "/capabilities"} {
		careerHTTPErrorCode(t, careerHTTPRequest(t, r, machine, "GET", path, "", 403), 1002)
	}
	capabilities := careerHTTPRequest(t, r, ctx, "GET", "/capabilities", "", 200)["data"].(map[string]any)
	require.Len(t, capabilities["modules"], 15)
	require.Equal(t, false, capabilities["openviking_context"])
	require.NoError(t, db.Migrator().DropTable(&types.CareerProfile{}, &types.CareerGoal{}))
	for _, path := range []string{"/profile", "/goals", "/dashboard"} {
		result := careerHTTPRequest(t, r, ctx, "GET", path, "", 503)
		careerHTTPErrorCode(t, result, 1008)
		require.NotContains(t, fmt.Sprint(result), "no such table")
	}
	careerHTTPErrorCode(t, careerHTTPRequest(t, r, ctx, "PUT", "/profile", `{"expected_revision":0}`, 503), 1008)
}

func TestCareerHTTPErrorMapping(t *testing.T) {
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.GET("/failure", func(c *gin.Context) { careerError(c, fmt.Errorf("db rejected PRIVATE RESUME")) })
	result := careerHTTPRequest(t, r, nil, http.MethodGet, "/failure", "", 503)
	careerHTTPErrorCode(t, result, 1008)
	require.NotContains(t, fmt.Sprint(result), "PRIVATE")
}
