package container

import (
	"context"
	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"testing"
)

func TestCareerGenerationRuntimeOffByDefault(t *testing.T) {
	for _, cfg := range []*config.Config{nil, {}, {CareerGeneration: &config.CareerGenerationConfig{Enabled: true}}} {
		value := provideCareerGenerationConfig(cfg)
		require.False(t, value.Enabled)
		require.Empty(t, value.AllowedModelIDs)
		// Disabled startup must not touch a cleaner, start a goroutine or enqueue work.
		startCareerGenerationReconciler(nil, value, nil)
	}
	cfg := &config.Config{CareerGeneration: &config.CareerGenerationConfig{Enabled: true, AllowedModelIDs: []string{"approved-model"}}}
	value := provideCareerGenerationConfig(cfg)
	require.True(t, value.Enabled)
	require.Equal(t, []string{"approved-model"}, value.AllowedModelIDs)
}

// Embedded interfaces deliberately have no operational implementation: resolving
// constructors must not read a DB/model, enqueue work or contact any provider.
type generationWiringModels struct{ interfaces.ModelService }
type generationWiringQueue struct{ interfaces.TaskEnqueuer }
type generationWiringMembers struct{ interfaces.CareerRepository }

func TestCareerGenerationProductionConstructors(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *config.Config { return &config.Config{} }))
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	require.NoError(t, c.Provide(func() interfaces.ModelService { return &generationWiringModels{} }))
	require.NoError(t, c.Provide(func() interfaces.TaskEnqueuer { return &generationWiringQueue{} }))
	require.NoError(t, c.Provide(func() interfaces.CareerRepository { return &generationWiringMembers{} }))
	registerCareerCredentials(c)
	registerCareerGeneration(c)
	called := false
	require.NoError(t, c.Invoke(func(
		repo interfaces.CareerGenerationRepository,
		intents interfaces.CareerGenerationIntentRepository,
		worker *service.CareerGenerationWorker,
		consent *service.CareerGenerationConsentService,
		caps *service.CareerGenerationCapabilitiesService,
		consentHandler *handler.CareerGenerationConsentHandler,
		capsHandler *handler.CareerGenerationCapabilitiesHandler,
		cfg careercompositionmodel.Config,
	) {
		called = true
		require.NotNil(t, repo)
		require.NotNil(t, intents)
		require.NotNil(t, worker)
		require.NotNil(t, consent)
		require.NotNil(t, caps)
		require.NotNil(t, consentHandler)
		require.NotNil(t, capsHandler)
		require.False(t, cfg.Enabled)
		startCareerGenerationReconciler(worker, cfg, nil)
	}))
	require.True(t, called)
}

func TestCareerGenerationReconcilerMissingCleanerFailsClosed(t *testing.T) {
	// A zero worker would panic if Reconcile were reached. A missing lifecycle
	// owner must return before spawning any background work even when enabled.
	require.NotPanics(t, func() {
		startCareerGenerationReconciler(&service.CareerGenerationWorker{}, careercompositionmodel.Config{Enabled: true}, nil)
	})
}

// Only constructor/readiness fixtures use this no-override credential resolver.
type generationWiringCredentials struct {
	interfaces.CareerCredentialRepository
}

func (*generationWiringCredentials) Resolve(_ context.Context, id string) (*types.CareerCredentialMaterial, error) {
	return &types.CareerCredentialMaterial{CareerCredentialState: types.CareerCredentialState{ModelID: id, Mode: "deployment"}}, nil
}
