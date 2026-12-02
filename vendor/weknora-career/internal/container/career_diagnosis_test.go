package container

import (
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"testing"
)

func TestCareerDiagnosisDefaultOffAndIndependentProductionBundle(t *testing.T) {
	for _, cfg := range []*config.Config{nil, {}, {CareerDiagnosis: &config.CareerDiagnosisConfig{Enabled: true}}, {CareerGeneration: &config.CareerGenerationConfig{Enabled: true, AllowedModelIDs: []string{"another-operation"}}}} {
		value := provideCareerDiagnosisConfig(cfg)
		require.False(t, value.Enabled)
		startCareerDiagnosis(nil, value, nil)
	}
	c := dig.New()
	require.NoError(t, c.Provide(func() *config.Config { return &config.Config{} }))
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	require.NoError(t, c.Provide(func() interfaces.ModelService { return &generationWiringModels{} }))
	require.NoError(t, c.Provide(func() interfaces.TaskEnqueuer { return &generationWiringQueue{} }))
	require.NoError(t, c.Provide(func() interfaces.CareerRepository { return &generationWiringMembers{} }))
	registerCareerCredentials(c)
	registerCareerDiagnosis(c)
	called := false
	require.NoError(t, c.Invoke(func(r interfaces.CareerDiagnosisRepository, s interfaces.CareerDiagnosisService, h *handler.CareerDiagnosisHandler) {
		called = true
		require.NotNil(t, r)
		require.NotNil(t, s)
		require.NotNil(t, h)
	}))
	require.True(t, called)
}
