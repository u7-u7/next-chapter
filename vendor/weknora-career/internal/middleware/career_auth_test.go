package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type careerAuthUsers struct {
	interfaces.UserService
	user   *types.User
	tenant uint64
}

func (s *careerAuthUsers) ValidateToken(context.Context, string) (*types.User, uint64, error) {
	return s.user, s.tenant, nil
}
func (s *careerAuthUsers) GetUserByID(context.Context, string) (*types.User, error) {
	return s.user, nil
}

type careerAuthMembers struct {
	*fakeMemberService
	anyCalls int
}

func (s *careerAuthMembers) HasAnyMembers(ctx context.Context, id uint64) (bool, error) {
	s.anyCalls++
	return s.fakeMemberService.HasAnyMembers(ctx, id)
}

// Exercises Auth -> validated-token identity -> authenticateJWTUser -> role
// admission with controlled service doubles. This is not a signed-JWT/login E2E.
func careerAuthRequest(t *testing.T, path, header string, user *types.User, jwtTenant uint64, members interfaces.TenantMemberService, rbac bool) (*httptest.ResponseRecorder, types.Caller) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	var caller types.Caller
	router := gin.New()
	cfg := cfgWithRBAC(rbac)
	cfg.Tenant.EnableCrossTenantAccess = true // Exercise the otherwise-permitted native superadmin path.
	router.Use(Auth(&fakeTenantService{tenant: &types.Tenant{ID: 11}}, &careerAuthUsers{user: user, tenant: jwtTenant}, members, nil, cfg))
	router.GET(path, func(c *gin.Context) {
		caller = types.CallerFromContext(c.Request.Context())
		c.Header("X-Test-Role", string(types.TenantRoleFromContext(c.Request.Context())))
		c.Status(http.StatusNoContent)
	})
	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.Header.Set("Authorization", "Bearer synthetic-validated-token")
	if header != "" {
		request.Header.Set("X-Tenant-ID", header)
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response, caller
}
func TestCareerAuthNeverRecreatesOrBypassesMembership(t *testing.T) {
	cases := []struct {
		name   string
		user   *types.User
		jwt    uint64
		header string
		setup  func(*careerAuthMembers)
	}{
		{"orphan home RBAC disabled", &types.User{ID: "alice", TenantID: 11, IsActive: true}, 11, "", nil},
		{"suspended home", &types.User{ID: "alice", TenantID: 11, IsActive: true}, 11, "", func(s *careerAuthMembers) {
			s.seedActive("alice", 11, types.TenantRoleOwner)
			s.members[memberKey("alice", 11)].Status = types.TenantMemberStatusSuspended
		}},
		{"lookup failure", &types.User{ID: "alice", TenantID: 11, IsActive: true}, 11, "", func(s *careerAuthMembers) { s.failGet = errors.New("synthetic PRIVATE lookup diagnostic") }},
		{"cross tenant system administrator", &types.User{ID: "alice", TenantID: 12, IsActive: true, CanAccessAllTenants: true, IsSystemAdmin: true}, 12, "11", nil},
		{"soft deleted active row", &types.User{ID: "alice", TenantID: 11, IsActive: true}, 11, "", func(s *careerAuthMembers) {
			s.seedActive("alice", 11, types.TenantRoleOwner)
			s.members[memberKey("alice", 11)].DeletedAt = gorm.DeletedAt{Time: time.Now(), Valid: true}
		}},
		{"wrong returned owner", &types.User{ID: "alice", TenantID: 11, IsActive: true}, 11, "", func(s *careerAuthMembers) {
			s.seedActive("alice", 11, types.TenantRoleOwner)
			s.members[memberKey("alice", 11)].UserID = "bob"
		}},
		{"wrong returned tenant", &types.User{ID: "alice", TenantID: 11, IsActive: true}, 11, "", func(s *careerAuthMembers) {
			s.seedActive("alice", 11, types.TenantRoleOwner)
			s.members[memberKey("alice", 11)].TenantID = 12
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, rbac := range []bool{false, true} {
				members := &careerAuthMembers{fakeMemberService: newFakeMemberService()}
				if tc.setup != nil {
					tc.setup(members)
				}
				response, caller := careerAuthRequest(t, "/api/v1/career/profile", tc.header, tc.user, tc.jwt, members, rbac)
				require.Equal(t, http.StatusForbidden, response.Code)
				require.Empty(t, caller.UserID)
				require.Empty(t, members.addCalls)
				require.Zero(t, members.anyCalls)
				require.NotContains(t, response.Body.String(), "PRIVATE")
				require.NotContains(t, response.Body.String(), "alice")
			}
		})
	}
	response, _ := careerAuthRequest(t, "/api/v1/career/profile", "", &types.User{ID: "alice", TenantID: 11, IsActive: true}, 11, nil, false)
	require.Equal(t, http.StatusForbidden, response.Code)
}
func TestCareerAuthExistingMembersIncludingHomelessWork(t *testing.T) {
	for _, tc := range []struct {
		name      string
		home, jwt uint64
		header    string
		role      types.TenantRole
	}{
		{"original home owner", 11, 11, "", types.TenantRoleOwner},
		{"joined other workspace", 12, 11, "", types.TenantRoleViewer},
		{"homeless first active membership", 0, 0, "", types.TenantRoleContributor},
		{"homeless header selection", 0, 0, "11", types.TenantRoleViewer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			members := &careerAuthMembers{fakeMemberService: newFakeMemberService()}
			members.seedActive("alice", 11, tc.role)
			response, caller := careerAuthRequest(t, "/api/v1/career/resumes", tc.header, &types.User{ID: "alice", TenantID: tc.home, IsActive: true}, tc.jwt, members, false)
			require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
			require.Equal(t, string(tc.role), response.Header().Get("X-Test-Role"))
			require.Equal(t, "alice", caller.UserID)
			require.EqualValues(t, 11, caller.TenantID)
			require.Empty(t, members.addCalls)
			require.Zero(t, members.anyCalls)
		})
	}
}
func TestCareerAuthDoesNotChangeNativeSelfHeal(t *testing.T) {
	for _, path := range []string{"/api/v1/knowledge-bases", "/api/v1/career-other/profile"} {
		members := &careerAuthMembers{fakeMemberService: newFakeMemberService()}
		response, _ := careerAuthRequest(t, path, "", &types.User{ID: "alice", TenantID: 11, IsActive: true}, 11, members, false)
		require.Equal(t, http.StatusNoContent, response.Code)
		require.Len(t, members.addCalls, 1)
		require.Equal(t, 1, members.anyCalls)
	}
	members := &careerAuthMembers{fakeMemberService: newFakeMemberService()}
	response, _ := careerAuthRequest(t, "/api/v1/knowledge-bases", "11", &types.User{ID: "alice", TenantID: 12, IsActive: true, CanAccessAllTenants: true}, 12, members, false)
	require.Equal(t, http.StatusNoContent, response.Code)
	require.Empty(t, members.addCalls)
}
