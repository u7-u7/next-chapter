package types

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCareerScopeRequiresPositiveTenantAndWebUser(t *testing.T) {
	tenant := context.WithValue(context.Background(), TenantIDContextKey, uint64(11))
	for _, ctx := range []context.Context{nil, context.Background(), tenant, WithPrincipal(context.Background(), Principal{Type: PrincipalWebUser, ID: "alice"}), WithPrincipal(context.WithValue(context.Background(), TenantIDContextKey, "11"), Principal{Type: PrincipalWebUser, ID: "alice"})} {
		_, err := CareerScopeFromContext(ctx)
		require.ErrorIs(t, err, ErrCareerUnauthorized)
	}
	fallback := context.WithValue(tenant, UserIDContextKey, "alice")
	scope, err := CareerScopeFromContext(fallback)
	require.NoError(t, err)
	require.Equal(t, CareerScope{TenantID: 11, SubjectID: "web_user:alice"}, scope)
	for _, kind := range []string{PrincipalAPITenant, PrincipalAPIPlatform, PrincipalAPIExternalUser, PrincipalIMUser, PrincipalEmbedSession, PrincipalMCPEndpoint} {
		_, err = CareerScopeFromContext(WithPrincipal(fallback, Principal{Type: kind, ID: "alice"}))
		require.ErrorIs(t, err, ErrCareerForbidden, "explicit machine identity must not fall back to web user")
	}
}

func TestCareerJSONDoesNotExposeOwnershipAndKeepsUnknownCountsNull(t *testing.T) {
	body, err := json.Marshal(CareerProfile{TenantID: 11, SubjectID: "private-owner"})
	require.NoError(t, err)
	require.NotContains(t, string(body), "tenant_id")
	require.NotContains(t, string(body), "subject_id")
	require.NotContains(t, string(body), "private-owner")
	body, err = json.Marshal(CareerDashboard{})
	require.NoError(t, err)
	for _, field := range []string{"resume_count", "application_count", "completed_interview_count", "learning_checkin_count"} {
		require.Contains(t, string(body), `"`+field+`":null`)
	}
}
