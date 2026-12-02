package container

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	research "github.com/Tencent/WeKnora/internal/application/careeragentmodel"
	answer "github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	composition "github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	diagnosis "github.com/Tencent/WeKnora/internal/application/careerdiagnosismodel"
	interview "github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	rewrite "github.com/Tencent/WeKnora/internal/application/careerrewritemodel"
	roadmap "github.com/Tencent/WeKnora/internal/application/careerroadmapmodel"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/gorm"
)

type diagnosisCatalogNative struct {
	interfaces.ModelService
	model *types.Model
}

func (n diagnosisCatalogNative) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	if !api.IsPrivateModelCall(ctx) || id != n.model.ID {
		return nil, types.ErrCareerCredentialUnavailable
	}
	return n.model, nil
}

type diagnosisCatalogMembers struct{ interfaces.CareerRepository }

func (diagnosisCatalogMembers) GetProfile(context.Context) (*types.CareerProfile, error) {
	return &types.CareerProfile{}, nil
}

type diagnosisCatalogCredentials struct {
	interfaces.CareerCredentialRepository
	state *types.CareerCredentialState
	key   string
}

func (c *diagnosisCatalogCredentials) EncryptionAvailable() bool { return true }
func (c *diagnosisCatalogCredentials) List(context.Context) ([]types.CareerCredentialState, error) {
	if c.state == nil {
		return []types.CareerCredentialState{}, nil
	}
	return []types.CareerCredentialState{*c.state}, nil
}
func (c *diagnosisCatalogCredentials) Put(_ context.Context, id string, in types.CareerCredentialWrite) (*types.CareerCredentialState, error) {
	c.key = in.APIKey
	c.state = &types.CareerCredentialState{ModelID: id, Revision: 1, Mode: in.Mode}
	return c.state, nil
}
func (c *diagnosisCatalogCredentials) Resolve(context.Context, string) (*types.CareerCredentialMaterial, error) {
	if c.state == nil {
		return &types.CareerCredentialMaterial{CareerCredentialState: types.CareerCredentialState{Mode: "deployment"}}, nil
	}
	return &types.CareerCredentialMaterial{CareerCredentialState: *c.state, APIKey: c.key}, nil
}

type diagnosisCatalogPreferences struct {
	interfaces.CareerPreferencesRepository
	row types.CareerPreferenceView
}

func (p *diagnosisCatalogPreferences) Get(context.Context) (*types.CareerPreferenceView, error) {
	return &p.row, nil
}
func (p *diagnosisCatalogPreferences) Put(_ context.Context, in types.CareerPreferenceWrite) (*types.CareerPreferenceView, error) {
	p.row.Preferences.CareerPreferenceFields = in.CareerPreferenceFields
	p.row.Preferences.Revision++
	return &p.row, nil
}

type diagnosisCatalogInterview struct {
	interfaces.CareerInterviewGenerationService
}

func (diagnosisCatalogInterview) Capabilities(context.Context) (*types.CareerInterviewGenerationCapabilities, error) {
	return &types.CareerInterviewGenerationCapabilities{Reason: "disabled", Models: []types.CareerInterviewModelChoice{}}, nil
}

type diagnosisCatalogRoadmap struct {
	interfaces.CareerRoadmapGenerationService
}

func (diagnosisCatalogRoadmap) Capabilities(context.Context) (*types.CareerRoadmapGenerationCapabilities, error) {
	return &types.CareerRoadmapGenerationCapabilities{Reason: "disabled", Models: []types.CareerInterviewModelChoice{}}, nil
}

type independentResearchCatalogRepository struct {
	interfaces.CareerAgentRepository
}

func (independentResearchCatalogRepository) Available(context.Context) error { return nil }

type independentResearchCatalogKnowledge struct {
	interfaces.CareerKnowledgeService
	ready *bool
}

func (k independentResearchCatalogKnowledge) Capabilities(context.Context) (*types.CareerKnowledgeCapabilities, error) {
	return &types.CareerKnowledgeCapabilities{Available: *k.ready, Keyword: *k.ready}, nil
}

func TestCareerResearchOnlyProductionCatalogsKeepOtherPurposesDisabled(t *testing.T) {
	privatePurposeCatalog(t, "research")
}
func TestCareerDiagnosisOnlyProductionCatalogsKeepOtherPurposesDisabled(t *testing.T) {
	privatePurposeCatalog(t, "diagnosis")
}
func TestCareerRewriteOnlyProductionCatalogsKeepOrderingDisabled(t *testing.T) {
	privatePurposeCatalog(t, "rewrite")
}
func privatePurposeCatalog(t *testing.T, purpose string) {
	cfg := &config.Config{}
	switch purpose {
	case "rewrite":
		cfg.CareerRewriteGeneration = &config.CareerRewriteGenerationConfig{Enabled: true, AllowedModelIDs: []string{"rewrite-only", "rewrite-only"}}
	case "research":
		cfg.CareerAgent = &config.CareerAgentConfig{Enabled: true, AllowedModelIDs: []string{"research-only", "research-only"}}
	case "diagnosis":
		cfg.CareerDiagnosis = &config.CareerDiagnosisConfig{Enabled: true, AllowedModelIDs: []string{"diagnosis-only"}}
	}
	native := &types.Model{ID: purpose + "-only", TenantID: 11, Name: "SYNTHETIC metadata and personal-key configuration", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://127.0.0.1/v1", ContextWindow: 131072, MaxOutputTokens: 4096}}
	credentials := &diagnosisCatalogCredentials{}
	preferences := &diagnosisCatalogPreferences{}
	c := dig.New()
	require.NoError(t, c.Provide(func() *config.Config { return cfg }))
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	require.NoError(t, c.Provide(func() interfaces.ModelService { return diagnosisCatalogNative{model: native} }))
	require.NoError(t, c.Provide(func() interfaces.CareerRepository { return diagnosisCatalogMembers{} }))
	require.NoError(t, c.Provide(func() interfaces.TaskEnqueuer { return &generationWiringQueue{} }))
	require.NoError(t, c.Provide(provideCareerInterviewGenerationConfig))
	require.NoError(t, c.Provide(provideCareerRoadmapGenerationConfig))
	require.NoError(t, c.Provide(func() interfaces.CareerInterviewGenerationService { return diagnosisCatalogInterview{} }))
	require.NoError(t, c.Provide(func() interfaces.CareerRoadmapGenerationService { return diagnosisCatalogRoadmap{} }))
	require.NoError(t, c.Provide(func() *service.CareerAgentTools { return &service.CareerAgentTools{} }))
	retrievalReady := true
	require.NoError(t, c.Provide(func() interfaces.CareerKnowledgeService {
		return independentResearchCatalogKnowledge{ready: &retrievalReady}
	}))
	require.NoError(t, c.Provide(func() service.CareerKnowledgeConfig { return service.CareerKnowledgeConfig{} }))
	require.NoError(t, c.Provide(func() *service.CareerNativeIndexMaintenance {
		return service.NewCareerNativeIndexMaintenance(nil, time.Second)
	}))
	registerCareerCredentials(c)
	registerCareerGeneration(c)
	registerCareerDiagnosis(c)
	registerCareerPreferences(c)
	require.NoError(t, c.Decorate(func(interfaces.CareerAgentRepository) interfaces.CareerAgentRepository {
		return independentResearchCatalogRepository{}
	}))
	require.NoError(t, c.Decorate(func(interfaces.CareerCredentialRepository) interfaces.CareerCredentialRepository { return credentials }))
	require.NoError(t, c.Decorate(func(interfaces.CareerPreferencesRepository) interfaces.CareerPreferencesRepository {
		return preferences
	}))
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	require.NoError(t, c.Invoke(func(keys interfaces.CareerCredentialService, prefs interfaces.CareerPreferencesService, catalog interfaces.CareerPreferenceModelCatalog, private *service.CareerPrivateModels, cc composition.Config, ic interview.Config, rc roadmap.Config, ec service.CareerEmbeddingConfig, ac answer.Config, wc rewrite.Config, dc diagnosis.Config, researchConfig research.Config, capabilities *service.CareerGenerationCapabilitiesService) {
		require.False(t, cc.Enabled)
		require.False(t, ic.Enabled)
		require.False(t, rc.Enabled)
		require.False(t, ec.Enabled)
		require.False(t, ac.Enabled)
		require.Equal(t, purpose == "rewrite", wc.Enabled)
		require.Equal(t, purpose == "diagnosis", dc.Enabled)
		require.Equal(t, purpose == "research", researchConfig.Enabled)
		ordering, e := capabilities.Capabilities(ctx)
		require.NoError(t, e)
		require.False(t, ordering.Available)
		require.Empty(t, ordering.Models)
		page, e := keys.Get(ctx)
		require.NoError(t, e)
		require.Len(t, page.Targets, 1)
		require.Equal(t, native.ID, page.Targets[0].ModelID)
		personal := "SYNTHETIC-PERSONAL-INDEPENDENT-CATALOG"
		saved, e := keys.Put(ctx, native.ID, types.CareerCredentialWrite{Mode: "personal", APIKey: personal})
		require.NoError(t, e)
		require.Equal(t, "personal", saved.Mode)
		resolved, e := private.GetModelByID(api.WithPrivateModelCall(ctx), native.ID)
		require.NoError(t, e)
		require.Equal(t, personal, resolved.Parameters.APIKey)
		require.Empty(t, native.Parameters.APIKey, "configuration must not borrow or mutate a deployment key")
		choices, e := catalog.Choices(ctx)
		require.NoError(t, e)
		require.Len(t, choices, 1)
		require.Equal(t, native.ID, choices[0].ID)
		selected, e := prefs.Put(ctx, types.CareerPreferenceWrite{CareerPreferenceFields: types.CareerPreferenceFields{PreferredChatModelID: native.ID, DailyModelCallLimit: 3}})
		require.NoError(t, e)
		require.Equal(t, native.ID, selected.Preferences.PreferredChatModelID)
		require.False(t, selected.Preferences.AllowModelTransmission)
		public, e := json.Marshal(selected)
		require.NoError(t, e)
		require.NotContains(t, string(public), personal)

		page, e = keys.Get(ctx)
		require.NoError(t, e)
		keyPage, e := json.Marshal(page)
		require.NoError(t, e)
		require.NotContains(t, string(keyPage), personal)
		require.NotContains(t, string(keyPage), "CAREER-METADATA-ONLY-NOT-A-CREDENTIAL")
		if purpose == "rewrite" {
			// Constructors must snapshot allowlists, not retain writable config slices.
			for index := range wc.AllowedModelIDs {
				wc.AllowedModelIDs[index] = "changed-after-construction"
			}
			page, e = keys.Get(ctx)
			require.NoError(t, e)
			require.Len(t, page.Targets, 1)
			choices, e = catalog.Choices(ctx)
			require.NoError(t, e)
			require.Len(t, choices, 1)
		}
		if purpose == "research" {
			retrievalReady = false
			choices, e = catalog.Choices(ctx)
			require.NoError(t, e)
			require.Empty(t, choices, "research models with no private retrieval are not ready defaults")
			page, e = keys.Get(ctx)
			require.NoError(t, e)
			require.Len(t, page.Targets, 1, "the owner can configure the key while retrieval is unavailable")
			retrievalReady = true
		}
		native.Type = types.ModelTypeEmbedding
		page, e = keys.Get(ctx)
		require.NoError(t, e)
		require.Empty(t, page.Targets, "chat purpose must not authorize embedding credentials")
		native.Type = types.ModelTypeKnowledgeQA
		native.TenantID = 12
		page, e = keys.Get(ctx)
		require.NoError(t, e)
		require.Empty(t, page.Targets)
		choices, e = catalog.Choices(ctx)
		require.NoError(t, e)
		require.Empty(t, choices, "foreign native metadata is never a preference choice")
		native.TenantID = 11
		disabled := service.NewCareerCredentialService(credentials, diagnosisCatalogNative{model: native}, composition.Config{}, interview.Config{}, roadmap.Config{}, service.CareerEmbeddingConfig{}, answer.Config{}, rewrite.Config{}, diagnosis.Config{}, research.Config{})
		page, e = disabled.Get(ctx)
		require.NoError(t, e)
		require.Empty(t, page.Targets)
		_, e = disabled.Put(ctx, native.ID, types.CareerCredentialWrite{Mode: "personal", APIKey: personal})
		require.ErrorIs(t, e, types.ErrCareerCredentialUnavailable)
		blocked, e := disabled.Put(ctx, native.ID, types.CareerCredentialWrite{Mode: "blocked"})
		require.NoError(t, e)
		require.Equal(t, "blocked", blocked.Mode, "withdrawing an existing key survives feature disablement")
	}))
}

type rewriteCatalogDeniedMembers struct{ interfaces.CareerRepository }

func (rewriteCatalogDeniedMembers) GetProfile(context.Context) (*types.CareerProfile, error) {
	return nil, types.ErrCareerForbidden
}

type rewriteCatalogUnreadNative struct{ interfaces.ModelService }

func (rewriteCatalogUnreadNative) GetModelByID(context.Context, string) (*types.Model, error) {
	panic("native metadata read before active membership")
}
func TestCareerRewriteCatalogRequiresCurrentMembershipBeforeNativeMetadata(t *testing.T) {
	capabilities := service.NewCareerGenerationCapabilitiesService(rewriteCatalogDeniedMembers{}, rewriteCatalogUnreadNative{}, composition.Config{}, rewrite.Config{Enabled: true, AllowedModelIDs: []string{"rewrite-only"}})
	catalog := service.NewCareerPreferenceModelCatalog(capabilities, diagnosisCatalogInterview{}, diagnosisCatalogRoadmap{}, nil, nil, nil)
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	_, e := catalog.Choices(ctx)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	_, e = catalog.Choices(context.Background())
	require.Error(t, e)
	disabled := service.NewCareerPreferenceModelCatalog(nil, diagnosisCatalogInterview{}, diagnosisCatalogRoadmap{}, nil, nil, nil)
	choices, e := disabled.Choices(ctx)
	require.NoError(t, e)
	require.Empty(t, choices, "a disabled optional rewrite purpose must not make an empty catalog unavailable")
}
