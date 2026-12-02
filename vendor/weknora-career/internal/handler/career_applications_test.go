package handler

import (
	"context"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

type applicationHTTPDouble struct {
	interfaces.CareerApplicationService
	calls int
	err   error
}

func (s *applicationHTTPDouble) Create(context.Context, types.CareerApplicationFields, string) (*types.CareerApplication, error) {
	s.calls++
	return &types.CareerApplication{}, s.err
}
func (s *applicationHTTPDouble) Update(context.Context, string, int64, types.CareerApplicationFields) (*types.CareerApplication, error) {
	s.calls++
	return &types.CareerApplication{}, s.err
}
func (s *applicationHTTPDouble) Delete(context.Context, string, int64) error { s.calls++; return s.err }
func (s *applicationHTTPDouble) CreateItem(context.Context, string, types.CareerApplicationItemFields, string) (*types.CareerApplicationItem, error) {
	s.calls++
	return &types.CareerApplicationItem{}, s.err
}
func (s *applicationHTTPDouble) UpdateItem(context.Context, string, string, int64, types.CareerApplicationItemFields) (*types.CareerApplicationItem, error) {
	s.calls++
	return &types.CareerApplicationItem{}, s.err
}
func (s *applicationHTTPDouble) DeleteItem(context.Context, string, string, int64) error {
	s.calls++
	return s.err
}
func (s *applicationHTTPDouble) Get(context.Context, string) (*types.CareerApplication, error) {
	s.calls++
	return &types.CareerApplication{}, s.err
}
func (s *applicationHTTPDouble) GetItem(context.Context, string, string) (*types.CareerApplicationItem, error) {
	s.calls++
	return &types.CareerApplicationItem{}, s.err
}
func (s *applicationHTTPDouble) List(context.Context, string, int, int) ([]*types.CareerApplication, int64, error) {
	s.calls++
	return []*types.CareerApplication{}, 0, s.err
}
func (s *applicationHTTPDouble) ListItems(context.Context, string, int, int) ([]*types.CareerApplicationItem, int64, error) {
	s.calls++
	return []*types.CareerApplicationItem{}, 0, s.err
}
func (s *applicationHTTPDouble) History(context.Context, string, int, int) ([]*types.CareerApplicationEvent, int64, error) {
	s.calls++
	return []*types.CareerApplicationEvent{}, 0, s.err
}
func applicationHTTP(t *testing.T, s *applicationHTTPDouble, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler())
	h := NewCareerApplicationHandler(s)
	r.POST("/applications", h.Create)
	r.GET("/applications", h.List)
	r.GET("/applications/:application_id", h.Get)
	r.PUT("/applications/:application_id", h.Update)
	r.DELETE("/applications/:application_id", h.Delete)
	r.POST("/applications/:application_id/items", h.CreateItem)
	r.GET("/applications/:application_id/items", h.ListItems)
	r.GET("/applications/:application_id/items/:item_id", h.GetItem)
	r.PUT("/applications/:application_id/items/:item_id", h.UpdateItem)
	r.DELETE("/applications/:application_id/items/:item_id", h.DeleteItem)
	r.GET("/applications/:application_id/history", h.History)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(method, path, strings.NewReader(body)))
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	return out
}
func TestCareerApplicationHTTPStrictBodies(t *testing.T) {
	body := `{"company":"公司","role":"岗位","stage":"saved","idempotency_key":"` + uuid.NewString() + `"}`
	s := &applicationHTTPDouble{}
	require.Equal(t, 201, applicationHTTP(t, s, "POST", "/applications", body).Code)
	for _, bad := range []string{"null", "{}", body + "{}", strings.Replace(body, `"company":"公司"`, `"company":null`, 1), strings.Replace(body, `"stage":"saved"`, `"stage":"saved","stage":"offer"`, 1), strings.Replace(body, `"stage":"saved"`, `"stage":"saved","owner":"other"`, 1), strings.Replace(body, `"stage":"saved"`, `"stage":"saved","city":null`, 1), strings.Replace(body, `"stage":"saved"`, `"stage":"saved","applied_at":"2026-10-30T12:00:00+24:00"`, 1)} {
		s := &applicationHTTPDouble{}
		out := applicationHTTP(t, s, "POST", "/applications", bad)
		require.GreaterOrEqual(t, out.Code, 400)
		require.Zero(t, s.calls)
	}
	for _, body := range []string{`{}`, `{"expected_revision":null}`, `{"expected_revision":1,"owner":"x"}`, `{"expected_revision":1,"expected_revision":2}`} {
		s := &applicationHTTPDouble{}
		require.GreaterOrEqual(t, applicationHTTP(t, s, "DELETE", "/applications/id", body).Code, 400)
		require.Zero(t, s.calls)
	}
}
func TestCareerApplicationHTTPNestedShapesAndQueries(t *testing.T) {
	body := `{"kind":"todo","title":"完成","todo":{"status":"open"},"idempotency_key":"` + uuid.NewString() + `"}`
	s := &applicationHTTPDouble{}
	require.Equal(t, 201, applicationHTTP(t, s, "POST", "/applications/id/items", body).Code)
	for _, bad := range []string{strings.Replace(body, `"status":"open"`, `"status":null`, 1), strings.Replace(body, `"status":"open"`, `"status":"open","owner":"x"`, 1), strings.Replace(body, `"status":"open"`, `"status":"open","status":"done"`, 1), strings.Replace(body, `"todo":{"status":"open"}`, `"todo":null`, 1), strings.Replace(body, `"kind":"todo"`, `"kind":"interview"`, 1), strings.Replace(body, `"kind":"todo"`, `"kind":"todo","offer":{"status":"pending"}`, 1)} {
		s := &applicationHTTPDouble{}
		require.GreaterOrEqual(t, applicationHTTP(t, s, "POST", "/applications/id/items", bad).Code, 400)
		require.Zero(t, s.calls)
	}
	for _, q := range []string{"?limit=1&limit=2", "?owner=x", "?stage=%ZZ", "?stage=saved;owner=x", "?limit="} {
		s := &applicationHTTPDouble{}
		require.Equal(t, 422, applicationHTTP(t, s, "GET", "/applications"+q, "").Code)
		require.Zero(t, s.calls)
	}
	s = &applicationHTTPDouble{}
	require.Equal(t, 422, applicationHTTP(t, s, "GET", "/applications/id?revision=1", "").Code)
	require.Zero(t, s.calls)
	s = &applicationHTTPDouble{err: types.ErrCareerApplicationLimit}
	out := applicationHTTP(t, s, "GET", "/applications", "")
	require.Equal(t, 422, out.Code)
	require.Contains(t, out.Body.String(), "application_capacity_exceeded")
}
