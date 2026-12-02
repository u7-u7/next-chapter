package service

import (
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"testing"
)

type generationCapabilityMembers struct {
	interfaces.CareerRepository
	err   error
	calls int
}

func (m *generationCapabilityMembers) GetProfile(context.Context) (*types.CareerProfile, error) {
	m.calls++
	return nil, m.err
}

type generationCapabilityModels struct {
	interfaces.ModelService
	calls   int
	model   *types.Model
	private bool
}

func (m *generationCapabilityModels) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	m.calls++
	m.private = api.IsPrivateModelCall(ctx)
	return m.model, nil
}
func TestCareerGenerationCapabilitiesDisabledAndScoped(t *testing.T) {
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	members := &generationCapabilityMembers{}
	models := &generationCapabilityModels{}
	s := NewCareerGenerationCapabilitiesService(members, models, careercompositionmodel.Config{})
	out, err := s.Capabilities(ctx)
	require.NoError(t, err)
	require.False(t, out.Available)
	require.Equal(t, "disabled", out.Reason)
	require.Empty(t, out.Models)
	require.Zero(t, models.calls)
	_, err = s.Capabilities(context.Background())
	require.Error(t, err)
	models.model = &types.Model{ID: "model", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "synthetic-private-key"}}
	s = NewCareerGenerationCapabilitiesService(members, models, careercompositionmodel.Config{Enabled: true, AllowedModelIDs: []string{"model", "model"}})
	members.err = types.ErrCareerForbidden
	_, err = s.Capabilities(ctx)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	require.Zero(t, models.calls)
	members.err = nil
	out, err = s.Capabilities(ctx)
	require.NoError(t, err)
	require.True(t, out.Available)
	require.Len(t, out.Models, 1)
	require.Equal(t, "https://api.openai.com", out.Models[0].Destination)
	require.True(t, models.private)
	require.Equal(t, 1, models.calls)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "synthetic-private-key")
	require.NotContains(t, string(raw), "digest")
	models.model.TenantID = 12
	out, err = s.Capabilities(ctx)
	require.NoError(t, err)
	require.False(t, out.Available)
	require.Empty(t, out.Models)
}
