package access

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func careerSourceCaller(tenant uint64, user string, role types.TenantRole) context.Context {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, tenant)
	ctx = context.WithValue(ctx, types.UserIDContextKey, user)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: user})
	return types.WithCaller(ctx, types.Caller{TenantID: tenant, UserID: user, Role: role})
}

func TestCareerSourceOwnerRequiresExactPersonalScope(t *testing.T) {
	for _, role := range []types.TenantRole{types.TenantRoleViewer, types.TenantRoleContributor, types.TenantRoleAdmin} {
		t.Run(string(role), func(t *testing.T) {
			ctx := careerSourceCaller(11, "alice", role)
			require.NoError(t, RequireCareerSourceOwner(ctx, 11, "web_user:alice"))
			for _, owner := range []struct {
				tenant  uint64
				subject string
			}{
				{11, "web_user:bob"}, {12, "web_user:alice"}, {12, "web_user:bob"},
				{0, "web_user:alice"}, {11, ""}, {11, "alice"}, {11, "web_user:alice "},
			} {
				require.ErrorIs(t, RequireCareerSourceOwner(ctx, owner.tenant, owner.subject), types.ErrCareerNotFound)
			}
		})
	}
}

func TestCareerSourceOwnerDoesNotAcceptMachineOrMissingIdentity(t *testing.T) {
	ctx := careerSourceCaller(11, "alice", types.TenantRoleAdmin)
	for _, kind := range []string{
		types.PrincipalAPITenant, types.PrincipalAPIPlatform, types.PrincipalAPIExternalUser,
		types.PrincipalIMUser, types.PrincipalEmbedChannel, types.PrincipalEmbedSession,
		types.PrincipalEmbedVisitor, types.PrincipalMCPEndpoint,
	} {
		t.Run(kind, func(t *testing.T) {
			machine := types.WithPrincipal(ctx, types.Principal{Type: kind, ID: "alice"})
			require.ErrorIs(t, RequireCareerSourceOwner(machine, 11, "web_user:alice"), types.ErrCareerForbidden)
		})
	}
	for _, scope := range []types.TenantAPIKeyScope{{}, {FullAccess: true}} {
		require.ErrorIs(t, RequireCareerSourceOwner(types.WithTenantAPIKeyScope(ctx, scope), 11, "web_user:alice"), types.ErrCareerForbidden)
	}
	for _, missing := range []context.Context{nil, context.Background(), context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11))} {
		require.ErrorIs(t, RequireCareerSourceOwner(missing, 11, "web_user:alice"), types.ErrCareerUnauthorized)
	}
}

func TestCareerSourceOwnerIgnoresKBRoleTaskAndSharedAgentGrants(t *testing.T) {
	ctx := careerSourceCaller(11, "mallory", types.TenantRoleAdmin)
	ctx = context.WithValue(ctx, types.SystemAdminContextKey, true)
	ctx = context.WithValue(ctx, types.UserContextKey, &types.User{ID: "mallory", CanAccessAllTenants: true})
	kb := &types.KnowledgeBase{ID: "private-source-kb", TenantID: 11}
	grant, err := ResolveKB(ctx, KBRequest{Caller: types.CallerFromContext(ctx)}, kb, types.OrgRoleEditor, nil, nil)
	require.NoError(t, err, "native same-tenant KB access is intentionally a different policy")
	ctx = grant.Context(ctx)
	require.True(t, HasKBGrant(ctx, kb.ID, 11, types.OrgRoleEditor))
	require.ErrorIs(t, RequireCareerSourceOwner(ctx, 11, "web_user:alice"), types.ErrCareerNotFound)

	worker, err := WithKBTaskWrite(ctx, kb, 11)
	require.NoError(t, err)
	require.ErrorIs(t, RequireCareerSourceOwner(logger.CloneContext(worker), 11, "web_user:alice"), types.ErrCareerNotFound)
	worker, err = WithKBTaskWrite(context.Background(), kb, 11)
	require.NoError(t, err)
	require.ErrorIs(t, RequireCareerSourceOwner(worker, 11, "web_user:alice"), types.ErrCareerUnauthorized)

	for _, mode := range []string{"all", "selected"} {
		shared := WithSharedAgent(ctx, &types.CustomAgent{TenantID: 11, Config: types.CustomAgentConfig{KBSelectionMode: mode, KnowledgeBases: []string{kb.ID}}})
		require.True(t, HasKBGrant(shared, kb.ID, 11, types.OrgRoleViewer))
		require.ErrorIs(t, RequireCareerSourceOwner(shared, 11, "web_user:alice"), types.ErrCareerNotFound)
	}
}

func TestCareerSourceOwnerRejectsExecutionOrIdentityPivots(t *testing.T) {
	ctx := careerSourceCaller(11, "alice", types.TenantRoleViewer)
	for _, changed := range []context.Context{
		types.WithExecutionTenant(ctx, 12),
		logger.CloneContext(types.WithExecutionTenant(ctx, 12)),
		types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "bob"}),
		types.WithCaller(ctx, types.Caller{TenantID: 11, UserID: "bob", Role: types.TenantRoleAdmin}),
		types.WithCaller(ctx, types.Caller{TenantID: 0, UserID: "alice"}),
	} {
		require.ErrorIs(t, RequireCareerSourceOwner(changed, 12, "web_user:alice"), types.ErrCareerForbidden)
	}
	shared := WithSharedAgent(ctx, &types.CustomAgent{TenantID: 12, Config: types.CustomAgentConfig{KBSelectionMode: "all"}})
	require.ErrorIs(t, RequireCareerSourceOwner(shared, 12, "web_user:alice"), types.ErrCareerForbidden)
	require.NoError(t, RequireCareerSourceOwner(logger.CloneContext(ctx), 11, "web_user:alice"))
}
