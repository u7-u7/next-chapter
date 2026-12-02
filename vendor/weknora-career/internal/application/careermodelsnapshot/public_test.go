package careermodelsnapshot_test

import (
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPublicZeroSnapshotCannotAuthorizeOrConstruct(t *testing.T) {
	scope := types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}
	for _, snapshot := range []*careermodelsnapshot.Snapshot{nil, {}, new(careermodelsnapshot.Snapshot)} {
		digest, err := snapshot.Digest()
		require.ErrorIs(t, err, careermodelsnapshot.ErrUnavailable)
		require.Empty(t, digest)
		require.False(t, snapshot.ValidFor(scope, "model"))
		disclosure, err := snapshot.Disclosure(scope, "model")
		require.ErrorIs(t, err, careermodelsnapshot.ErrUnavailable)
		require.Nil(t, disclosure)
		client, err := snapshot.NewChat(scope, "model")
		require.ErrorIs(t, err, careermodelsnapshot.ErrUnavailable)
		require.Nil(t, client)
	}
	frozen, err := careermodelsnapshot.Freeze(nil)
	require.ErrorIs(t, err, careermodelsnapshot.ErrUnavailable)
	require.Nil(t, frozen)
	digest, err := careermodelsnapshot.Fingerprint(nil)
	require.ErrorIs(t, err, careermodelsnapshot.ErrUnavailable)
	require.Empty(t, digest)
}

func TestPublicSnapshotRejectsMalformedScopesWithoutChangingLegacyHash(t *testing.T) {
	model := &types.Model{ID: "model", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://api.openai.com/v1"}}
	frozen, err := careermodelsnapshot.Freeze(model)
	require.NoError(t, err)
	for _, scope := range []types.CareerScope{{}, {TenantID: 0, SubjectID: "web_user:alice"}, {TenantID: 11}, {TenantID: 11, SubjectID: "alice"}, {TenantID: 11, SubjectID: "web_user:"}, {TenantID: 11, SubjectID: "web_user: "}, {TenantID: 11, SubjectID: "web_user:alice "}, {TenantID: 11, SubjectID: " web_user:alice"}, {TenantID: 11, SubjectID: "api_tenant:alice"}} {
		require.False(t, frozen.ValidFor(scope, "model"))
		disclosure, err := frozen.Disclosure(scope, "model")
		require.ErrorIs(t, err, careermodelsnapshot.ErrUnavailable)
		require.Nil(t, disclosure)
		client, err := frozen.NewChat(scope, "model")
		require.ErrorIs(t, err, careermodelsnapshot.ErrUnavailable)
		require.Nil(t, client)
	}
	// Fingerprinting is still a compatibility operation, never authorization.
	model.TenantID = 0
	zeroTenant, err := careermodelsnapshot.Freeze(model)
	require.NoError(t, err)
	digest, err := zeroTenant.Digest()
	require.NoError(t, err)
	require.Len(t, digest, 64)
	require.False(t, zeroTenant.ValidFor(types.CareerScope{SubjectID: "web_user:alice"}, "model"))
	disclosure, err := zeroTenant.Disclosure(types.CareerScope{SubjectID: "web_user:alice"}, "model")
	require.ErrorIs(t, err, careermodelsnapshot.ErrUnavailable)
	require.Nil(t, disclosure)
	client, err := zeroTenant.NewChat(types.CareerScope{SubjectID: "web_user:alice"}, "model")
	require.ErrorIs(t, err, careermodelsnapshot.ErrUnavailable)
	require.Nil(t, client)
}
