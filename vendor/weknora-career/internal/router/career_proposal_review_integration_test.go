package router

import (
	"context"
	"encoding/json"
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
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Called only after the existing real-PG/native-HTTP consent worker succeeds.
// This adds review history, never another model invocation. The surrounding
// match flow later deletes its source, and cleanup checks history access then.
func exerciseProposalReviewHTTP(t *testing.T, db *gorm.DB, alice, bob context.Context, runID, compositionID string, resume, job types.CareerStructure) {
	t.Helper()
	migration := func(direction string) string {
		raw, err := os.ReadFile(filepath.Join("../../migrations/versioned", "000144_career_proposal_reviews."+direction+".sql"))
		require.NoError(t, err)
		return string(raw)
	}
	if !db.Migrator().HasTable(&types.CareerProposalReview{}) {
		require.NoError(t, db.Exec(migration("up")).Error)
		require.NoError(t, db.Exec(migration("down")).Error)
		require.NoError(t, db.Exec(migration("up")).Error)
	}
	compositions := repository.NewCareerCompositionRepository(db)
	structures := repository.NewCareerStructureRepository(db)
	before, err := compositions.Get(alice, compositionID, 0)
	require.NoError(t, err)
	resumeBefore, err := structures.Get(alice, resume.ID, 0)
	require.NoError(t, err)
	jobBefore, err := structures.Get(alice, job.ID, 0)
	require.NoError(t, err)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	enabled := true
	RegisterCareerProposalReviewRoutes(r.Group("/api/v1"), handler.NewCareerProposalReviewHandler(service.NewCareerProposalReviewService(repository.NewCareerProposalReviewRepository(db))), &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	encode := func(v any) string { raw, e := json.Marshal(v); require.NoError(t, e); return string(raw) }
	request := func(ctx context.Context, method, path, body string, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/career"+path, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		r.ServeHTTP(out, req)
		require.Equal(t, status, out.Code, out.Body.String())
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
		for _, field := range []string{"subject_id", "tenant_id", "request_key", "model_digest", "lease_token"} {
			require.NotContains(t, out.Body.String(), `"`+field+`"`)
		}
		var decoded map[string]any
		require.NoError(t, json.Unmarshal(out.Body.Bytes(), &decoded))
		return decoded
	}
	decodeReview := func(v any) types.CareerProposalReviewView {
		var out types.CareerProposalReviewView
		require.NoError(t, json.Unmarshal([]byte(encode(v)), &out))
		return out
	}
	reviewPath := "/composition-generations/" + runID + "/review"
	approvePath := "/composition-generations/" + runID + "/approved-versions"
	listPath := "/resume-compositions/" + compositionID + "/approved-versions"
	initial := decodeReview(request(alice, "GET", reviewPath, "", 200)["data"])
	require.Zero(t, initial.Review.Revision)
	require.False(t, initial.CanApprove)
	require.False(t, initial.Stale)
	require.NotEmpty(t, initial.Review.Decisions)
	for _, d := range initial.Review.Decisions {
		require.Equal(t, "pending", d.Status)
	}
	request(bob, "GET", reviewPath, "", 404)
	request(context.Background(), "GET", reviewPath, "", 401)
	request(alice, "POST", approvePath, encode(map[string]any{"review_revision": 0, "explicit_confirm": true, "idempotency_key": uuid.NewString()}), 422)
	write := func(expected int, decisions []types.CareerProposalDecision) string {
		return encode(map[string]any{"expected_review_revision": expected, "decisions": decisions})
	}
	request(bob, "PUT", reviewPath, write(0, initial.Review.Decisions), 404)
	request(alice, "PUT", reviewPath, write(0, []types.CareerProposalDecision{}), 422)
	// Persist pending first: explicit confirmation alone cannot bypass undecided blocks.
	pending := decodeReview(request(alice, "PUT", reviewPath, write(0, initial.Review.Decisions), 200)["data"])
	require.Equal(t, 1, pending.Review.Revision)
	pendingApprove := encode(map[string]any{"review_revision": 1, "explicit_confirm": true, "idempotency_key": uuid.NewString()})
	request(alice, "POST", approvePath, pendingApprove, 409)
	decisions := append([]types.CareerProposalDecision(nil), pending.Review.Decisions...)
	for i := range decisions {
		decisions[i].Status = "accepted"
	}
	accepted := decodeReview(request(alice, "PUT", reviewPath, write(1, decisions), 200)["data"])
	require.Equal(t, 2, accepted.Review.Revision)
	require.True(t, accepted.CanApprove)
	require.Equal(t, initial.Groups, accepted.Groups, "review cannot rewrite source members")
	require.Equal(t, initial.BeforeOrder, accepted.BeforeOrder)
	request(alice, "PUT", reviewPath, write(1, decisions), 409)
	key := uuid.NewString()
	approval := encode(map[string]any{"review_revision": 2, "explicit_confirm": true, "idempotency_key": key})
	request(alice, "POST", approvePath, encode(map[string]any{"review_revision": 2, "explicit_confirm": false, "idempotency_key": key}), 422)
	request(bob, "POST", approvePath, approval, 404)
	approved := request(alice, "POST", approvePath, approval, 201)["data"].(map[string]any)
	approvedID := approved["id"].(string)
	require.JSONEq(t, encode(accepted.AfterOrder), encode(approved["block_order"]))
	replay := request(alice, "POST", approvePath, approval, 201)["data"].(map[string]any)
	// PostgreSQL stores microsecond timestamps; first response may retain Go's
	// sub-microsecond precision. All approval identity/content fields are exact.
	created, e := time.Parse(time.RFC3339Nano, approved["created_at"].(string))
	require.NoError(t, e)
	storedCreated, e := time.Parse(time.RFC3339Nano, replay["created_at"].(string))
	require.NoError(t, e)
	require.WithinDuration(t, created, storedCreated, time.Microsecond)
	approved["created_at"] = replay["created_at"]
	require.JSONEq(t, encode(approved), encode(replay))
	request(alice, "POST", approvePath, encode(map[string]any{"review_revision": 2, "explicit_confirm": true, "idempotency_key": uuid.NewString()}), 409)
	approvedPath := "/approved-versions/" + approvedID
	require.JSONEq(t, encode(approved), encode(request(alice, "GET", approvedPath, "", 200)["data"]))
	request(bob, "GET", approvedPath, "", 404)
	request(bob, "GET", listPath, "", 404)
	list := request(alice, "GET", listPath, "", 200)
	require.EqualValues(t, 1, list["total"])
	require.Len(t, list["data"].([]any), 1)
	require.JSONEq(t, encode(approved), encode(list["data"].([]any)[0]))
	// A newer decision version must not overwrite the earlier approval/history.
	rejected := append([]types.CareerProposalDecision(nil), decisions...)
	for i := range rejected {
		rejected[i].Status = "rejected"
	}
	latest := decodeReview(request(alice, "PUT", reviewPath, write(2, rejected), 200)["data"])
	require.Equal(t, 3, latest.Review.Revision)
	historic := decodeReview(request(alice, "GET", reviewPath+"?revision=2", "", 200)["data"])
	require.Equal(t, accepted.Review.RunID, historic.Review.RunID)
	require.Equal(t, accepted.Review.Revision, historic.Review.Revision)
	require.Equal(t, accepted.Review.Decisions, historic.Review.Decisions)
	require.WithinDuration(t, accepted.Review.CreatedAt, historic.Review.CreatedAt, time.Microsecond)
	require.Equal(t, accepted.AfterOrder, historic.AfterOrder)
	require.JSONEq(t, encode(approved), encode(request(alice, "GET", approvedPath, "", 200)["data"]))
	require.JSONEq(t, encode(approved), encode(request(alice, "POST", approvePath, approval, 201)["data"]))
	require.EqualValues(t, 1, request(alice, "GET", listPath, "", 200)["total"])
	exerciseApprovedDOCXHTTP(t, db, alice, bob, approvedID, accepted)
	// Neither saving decisions nor approving copies rewrites the canonical source
	// structures, base composition, layout review, or original ordering.
	after, err := compositions.Get(alice, compositionID, 0)
	require.NoError(t, err)
	require.Equal(t, before, after)
	resumeAfter, err := structures.Get(alice, resume.ID, 0)
	require.NoError(t, err)
	require.Equal(t, resumeBefore, resumeAfter)
	jobAfter, err := structures.Get(alice, job.ID, 0)
	require.NoError(t, err)
	require.Equal(t, jobBefore, jobAfter)
	require.Error(t, db.Exec(migration("down")).Error, "cannot discard nonempty review history")
	request(alice, "GET", approvedPath, "", 200)
	t.Cleanup(func() {
		// The enclosing exerciseMatchHTTP deletes the current JD before returning.
		// Its existing generation/match deletion assertions remain unchanged.
		request(alice, "GET", reviewPath, "", 404)
		request(alice, "GET", reviewPath+"?revision=2", "", 404)
		request(alice, "GET", approvedPath, "", 404)
		request(alice, "GET", listPath, "", 404)
	})
	t.Log("persistent private review: pending denial, complete-block CAS, explicit idempotent approval, immutable history and unchanged sources")
}
