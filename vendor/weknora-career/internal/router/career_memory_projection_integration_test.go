package router

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeropenviking"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Only the external transport is controlled. Grants, confirmations, sends,
// deletion previews and retained cleanup facts use real versioned PG storage.
type projectionHTTPRemote struct {
	mu     sync.Mutex
	owner  types.CareerScope
	files  map[careeropenviking.Ref]bool
	writes int
}

func (r *projectionHTTPRemote) Write(_ context.Context, scope types.CareerScope, ref careeropenviking.Ref, memory *types.CareerMemorySnapshot) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if scope != r.owner || memory.ID != ref.MemoryID || memory.Revision != ref.Revision || memory.Status != types.CareerMemoryConfirmed {
		return careeropenviking.ErrInvalid
	}
	r.files[ref] = true
	r.writes++
	return nil
}
func (r *projectionHTTPRemote) Delete(_ context.Context, scope types.CareerScope, ref careeropenviking.Ref) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if scope != r.owner {
		return careeropenviking.ErrUnauthorized
	}
	delete(r.files, ref)
	return nil
}
func (r *projectionHTTPRemote) Observe(_ context.Context, scope types.CareerScope, ref careeropenviking.Ref, _ string) (*careeropenviking.Observation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if scope != r.owner {
		return nil, careeropenviking.ErrUnauthorized
	}
	if r.files[ref] {
		return &careeropenviking.Observation{ContentState: "matching", MetadataState: "present", RetrievalState: "visible"}, nil
	}
	return &careeropenviking.Observation{ContentState: "absent", MetadataState: "absent", RetrievalState: "absent"}, nil
}
func exerciseMemoryProjectionHTTP(t *testing.T, db *gorm.DB, alice, bob context.Context) {
	t.Helper()
	scope, e := types.CareerScopeFromContext(alice)
	require.NoError(t, e)
	remote := &projectionHTTPRemote{owner: scope, files: map[careeropenviking.Ref]bool{}}
	repo := repository.NewCareerMemoryProjectionRepository(db)
	cfg := service.CareerProjectionConfig{Enabled: true, Destination: "http://127.0.0.1:18105", RecipientDigest: strings.Repeat("a", 64)}
	worker := service.NewCareerProjectionWorker(repo, remote, cfg.RecipientDigest, true)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(6 * time.Second):
			t.Error("projection worker did not stop")
		}
	}()
	require.Eventually(t, worker.Running, time.Second, time.Millisecond)
	engine := func(enabled bool) *gin.Engine {
		r := gin.New()
		r.ContextWithFallback = true
		r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler(), middleware.NewAPIKeyRouteAuthorizer().Middleware())
		rbac := true
		guards := &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &rbac}}}
		local := cfg
		local.Enabled = enabled
		RegisterCareerProjectionRoutes(r.Group("/api/v1"), handler.NewCareerProjectionHandler(service.NewCareerProjectionService(repo, local, worker)), guards)
		RegisterCareerMemoryRoutes(r.Group("/api/v1"), handler.NewCareerMemoryHandler(service.NewCareerMemoryService(repository.NewCareerMemoryRepository(db))), guards)
		RegisterCareerDeletionImpactRoutes(r.Group("/api/v1"), handler.NewCareerDeletionImpactHandler(service.NewCareerDeletionImpactService(repository.NewCareerDeletionImpactRepository(db))), guards)
		return r
	}
	r, disabled := engine(true), engine(false)
	request := func(r *gin.Engine, ctx context.Context, method, path string, body any, status int) json.RawMessage {
		t.Helper()
		var raw []byte
		if body != nil {
			var e error
			raw, e = json.Marshal(body)
			require.NoError(t, e)
		}
		req := httptest.NewRequest(method, "/api/v1/career"+path, strings.NewReader(string(raw))).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		r.ServeHTTP(out, req)
		require.Equal(t, status, out.Code, out.Body.String())
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
		for _, field := range []string{"tenant_id", "subject_id", "request_key", "recipient_digest", "body_sha256", "lease_token", "send_token", "membership_id", "model_id"} {
			require.NotContains(t, out.Body.String(), `"`+field+`"`)
		}
		if status >= 400 {
			require.NotContains(t, out.Body.String(), "SYNTHETIC_PRIVATE")
		}
		var wire struct {
			Data json.RawMessage `json:"data"`
		}
		require.NoError(t, json.Unmarshal(out.Body.Bytes(), &wire))
		return wire.Data
	}
	decode := func(v json.RawMessage, target any) { require.NoError(t, json.Unmarshal(v, target)) }
	request(r, context.Background(), "GET", "/memory-projections/capabilities", nil, 401)
	request(r, types.WithTenantAPIKeyScope(alice, types.TenantAPIKeyScope{FullAccess: true}), "GET", "/memory-projections/capabilities", nil, 403)
	var m types.CareerMemoryView
	decode(request(r, alice, "POST", "/memories", types.CareerMemoryCreateWrite{CareerMemoryContent: types.CareerMemoryContent{Kind: "preference", Content: "SYNTHETIC_PRIVATE 请先从简单问题开始。"}, SourceRefs: []types.CareerMemorySourceRef{}, IdempotencyKey: uuid.NewString()}, 201), &m)
	issue := types.CareerProjectionIssue{MemoryID: m.ID, ExpectedRevision: 2, Purpose: "interview_practice", UseUntil: time.Now().UTC().Add(time.Hour)}
	request(r, alice, "POST", "/memory-projections/intents", issue, 409)
	decode(request(r, alice, "POST", "/memories/"+m.ID+"/confirm", types.CareerMemoryConfirmWrite{ExpectedRevision: m.Revision, ExplicitConfirm: true, IdempotencyKey: uuid.NewString(), UsagePolicy: integrationMemoryUsagePolicy(t, db)}, 200), &m)
	request(r, bob, "POST", "/memory-projections/intents", issue, 404)
	request(r, alice, "POST", "/memory-projections/intents", map[string]any{"memory_id": m.ID, "expected_revision": 2, "purpose": issue.Purpose, "use_until": issue.UseUntil, "tenant_id": scope.TenantID}, 422)
	var preview types.CareerProjectionPreview
	decode(request(r, alice, "POST", "/memory-projections/intents", issue, 201), &preview)
	require.Equal(t, m.Content, preview.Content)
	require.Equal(t, cfg.Destination, preview.Destination)
	approve := types.CareerProjectionApprove{IdempotencyKey: uuid.NewString()}
	path := "/memory-projections/intents/" + preview.ID + "/confirm"
	request(r, alice, "POST", path, approve, 422)
	approve.ExplicitConfirm = true
	request(r, bob, "POST", path, approve, 404)
	var first types.CareerProjectionView
	decode(request(r, alice, "POST", path, approve, 202), &first)
	var replay types.CareerProjectionView
	decode(request(r, alice, "POST", path, approve, 202), &replay)
	require.Equal(t, first.ID, replay.ID)
	request(r, bob, "GET", "/memory-projections/"+first.ID, nil, 404)
	request(r, bob, "POST", "/memory-projections/"+first.ID+"/revoke", map[string]any{}, 404)
	ready := func(id string) {
		require.Eventually(t, func() bool {
			var v types.CareerProjectionView
			decode(request(r, alice, "GET", "/memory-projections/"+id, nil, 200), &v)
			return v.Ready && v.SendStarted && v.Acknowledged
		}, 5*time.Second, 20*time.Millisecond)
	}
	ready(first.ID)
	var list struct {
		Items []types.CareerProjectionView `json:"items"`
		Total int64                        `json:"total"`
	}
	decode(request(r, alice, "GET", "/memory-projections?memory_id="+m.ID+"&limit=10&offset=0", nil, 200), &list)
	require.EqualValues(t, 1, list.Total)
	decode(request(disabled, alice, "GET", "/memory-projections/"+first.ID, nil, 200), &replay)
	require.False(t, replay.Ready)
	request(disabled, alice, "POST", "/memory-projections/intents", issue, 503)
	decode(request(disabled, alice, "POST", "/memory-projections/"+first.ID+"/revoke", map[string]any{}, 200), &replay)
	require.NotNil(t, replay.RetiredAt)
	decode(request(r, alice, "POST", "/memory-projections/intents", issue, 201), &preview)
	var second types.CareerProjectionView
	decode(request(r, alice, "POST", "/memory-projections/intents/"+preview.ID+"/confirm", types.CareerProjectionApprove{ExplicitConfirm: true, IdempotencyKey: uuid.NewString()}, 202), &second)
	ready(second.ID)
	var impact types.CareerDeletionImpactPreview
	decode(request(r, alice, "POST", "/deletion-impact-previews", types.CareerDeletionPreviewWrite{Target: types.CareerDeletionTarget{Kind: "memory", ID: m.ID, ExpectedRevision: m.Revision, Operation: "delete"}}, 201), &impact)
	found := map[string]bool{}
	for _, item := range impact.Items {
		if item.Kind == "memory_projection" {
			require.Equal(t, "retire_projection", item.Action)
			require.True(t, item.DeliveryMayHaveOccurred)
			found[item.ID] = true
		}
	}
	require.True(t, found[first.ID])
	require.True(t, found[second.ID])
	apply := types.CareerDeletionApplyWrite{ExpectedDigest: impact.Digest, ExplicitCascadeConsent: true, IdempotencyKey: uuid.NewString()}
	request(r, bob, "POST", "/deletion-impact-previews/"+impact.ID+"/apply", apply, 404)
	request(r, alice, "POST", "/deletion-impact-previews/"+impact.ID+"/apply", apply, 200)
	var count int64
	require.NoError(t, db.Table("career_memories").Where("id=?", m.ID).Count(&count).Error)
	require.Zero(t, count)
	for _, id := range []string{first.ID, second.ID} {
		var retained types.CareerMemoryProjection
		require.NoError(t, db.Take(&retained, "id=?", id).Error)
		require.NotNil(t, retained.RetiredAt)
		decode(request(disabled, alice, "GET", "/memory-projections/"+id, nil, 200), &replay)
		require.NotNil(t, replay.RetiredAt)
	}
	remote.mu.Lock()
	writes := remote.writes
	remote.mu.Unlock()
	require.Equal(t, 2, writes)
}
