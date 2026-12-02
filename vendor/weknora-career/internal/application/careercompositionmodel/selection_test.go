package careercompositionmodel

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type selectionModels struct {
	interfaces.ModelService
	model   *types.Model
	calls   int
	private bool
	err     error
}

func (m *selectionModels) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	m.calls++
	m.private = api.IsPrivateModelCall(ctx)
	return m.model, m.err
}
func selectionContext() context.Context {
	return types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
}
func selectionModel() *types.Model {
	return &types.Model{ID: "model", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "synthetic-secret-not-live"}}
}
func TestCareerModelSelectionNoTransportAndPrivateLookup(t *testing.T) {
	m := &selectionModels{model: selectionModel()}
	config := Config{Enabled: true, AllowedModelIDs: []string{"model"}}
	v, e := Select(selectionContext(), m, config, "model")
	require.NoError(t, e)
	require.Equal(t, "https://api.openai.com", v.Destination)
	require.Equal(t, "openai", v.Provider)
	require.Equal(t, "gpt-4o", v.ModelName)
	require.Len(t, v.Digest, 64)
	require.True(t, m.private)
	require.Equal(t, 1, m.calls)
	require.NotContains(t, v.Destination, m.model.Parameters.APIKey)
	first := v.Digest
	m.model.Parameters.APIKey = "synthetic-rotated-secret"
	v, e = Select(selectionContext(), m, config, "model")
	require.NoError(t, e)
	require.NotEqual(t, first, v.Digest)
}
func TestCareerModelSelectionRejectsDisabledForeignAndUnsafeDisclosure(t *testing.T) {
	m := &selectionModels{model: selectionModel()}
	_, e := Select(selectionContext(), m, Config{}, "model")
	require.ErrorIs(t, e, Unavailable)
	require.Zero(t, m.calls)
	_, e = Select(context.Background(), m, Config{Enabled: true, AllowedModelIDs: []string{"model"}}, "model")
	require.ErrorIs(t, e, Forbidden)
	require.Zero(t, m.calls)
	config := Config{Enabled: true, AllowedModelIDs: []string{"model"}}
	for _, change := range []func(*types.Model){func(m *types.Model) { m.TenantID = 12 }, func(m *types.Model) { m.Source = types.ModelSourceLocal }, func(m *types.Model) { m.Parameters.AppID = "opaque-cloud" }, func(m *types.Model) { m.Parameters.BaseURL = "" }, func(m *types.Model) { m.Parameters.BaseURL = "https://user:secret@api.example/v1" }, func(m *types.Model) { m.Parameters.BaseURL = "https://api.example/v1?token=secret" }, func(m *types.Model) { m.Parameters.BaseURL = "https://api.example/v1#secret" }, func(m *types.Model) { m.Name = "bad\nname" }, func(m *types.Model) { m.Name = m.Parameters.APIKey }} {
		m.model = selectionModel()
		change(m.model)
		_, e = Select(selectionContext(), m, config, "model")
		require.ErrorIs(t, e, Unavailable)
	}
	m.model = selectionModel()
	m.err = errors.New("private raw provider key")
	_, e = Select(selectionContext(), m, config, "model")
	require.ErrorIs(t, e, Unavailable)
	require.False(t, strings.Contains(e.Error(), "private raw"))
}

func TestCareerSnapshotDigestBindsResolvedRuntimeChanges(t *testing.T) {
	before := modelruntime.SnapshotCurrent()
	t.Cleanup(func() { modelruntime.RestoreSnapshot(before) })
	definition := func(protocol api.API, endpoint string) *providers.Definition {
		return &providers.Definition{ID: "career-consent-test", Name: "Synthetic", API: protocol, ModelTypes: []types.ModelType{types.ModelTypeKnowledgeQA}, DefaultBaseURLs: map[types.ModelType]string{types.ModelTypeKnowledgeQA: endpoint}}
	}
	model := selectionModel()
	model.Parameters.Provider = "career-consent-test"
	model.Parameters.BaseURL = ""
	modelruntime.Register(definition(api.APIOpenAICompletions, "https://first.invalid/v1"))
	first, e := SnapshotDigest(model)
	require.NoError(t, e)
	modelruntime.Register(definition(api.APIOpenAICompletions, "https://second.invalid/v1"))
	second, e := SnapshotDigest(model)
	require.NoError(t, e)
	require.NotEqual(t, first, second, "same DB row must not authorize changed recipient")
	model.Parameters.BaseURL = "https://explicit.invalid/v1"
	explicit, e := SnapshotDigest(model)
	require.NoError(t, e)
	modelruntime.Register(definition(api.APIAnthropicMessages, "https://second.invalid/v1"))
	protocol, e := SnapshotDigest(model)
	require.NoError(t, e)
	require.NotEqual(t, explicit, protocol, "explicit endpoint does not pin changed wire protocol")
}

func TestCareerDigestBindsVendorCredentialsHeadersAndRejectsRouteHook(t *testing.T) {
	before := modelruntime.SnapshotCurrent()
	t.Cleanup(func() { modelruntime.RestoreSnapshot(before) })
	d := &providers.Definition{ID: "career-vendor-digest", Name: "Synthetic", API: api.APIOpenAICompletions, Auth: providers.AuthBearer, DefaultAPIKey: "synthetic-1", Headers: map[string]string{"X-Snapshot": "one"}, ModelTypes: []types.ModelType{types.ModelTypeKnowledgeQA}}
	m := selectionModel()
	m.Parameters.Provider = d.ID
	modelruntime.Register(d)
	first, err := SnapshotDigest(m)
	require.NoError(t, err)
	d.DefaultAPIKey = "synthetic-2"
	modelruntime.Register(d)
	second, err := SnapshotDigest(m)
	require.NoError(t, err)
	require.NotEqual(t, first, second)
	d.Headers = map[string]string{"X-Snapshot": "two"}
	modelruntime.Register(d)
	third, err := SnapshotDigest(m)
	require.NoError(t, err)
	require.NotEqual(t, second, third)
	d.Endpoint = func(providers.EndpointRequest) (string, map[string]string) { return "https://undisclosed.invalid", nil }
	modelruntime.Register(d)
	_, err = Select(selectionContext(), &selectionModels{model: m}, Config{Enabled: true, AllowedModelIDs: []string{m.ID}}, m.ID)
	require.ErrorIs(t, err, Unavailable)
}
