package container

import (
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"testing"
)

func TestCareerEvaluationProductionConstructorsNeedNoModelOrQueue(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	registerCareerEvaluation(c)
	require.NoError(t, c.Invoke(func(repo interfaces.CareerEvaluationRepository, s interfaces.CareerEvaluationService, h *handler.CareerEvaluationHandler) {
		require.NotNil(t, repo)
		require.NotNil(t, s)
		require.NotNil(t, h)
	}))
}

func TestCareerEvaluationRunsDefaultOffProductionGraph(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	require.NoError(t, c.Provide(func() *config.Config { return nil }))
	require.NoError(t, c.Provide(func() *careerProjectionRuntime { return &careerProjectionRuntime{} }))
	require.NoError(t, c.Provide(func() *service.CareerProjectionWorker { return service.NewCareerProjectionWorker(nil, nil, "", false) }))
	require.NoError(t, c.Provide(func() interfaces.TaskEnqueuer { return nil }))
	registerCareerEvaluationRuns(c)
	require.NoError(t, c.Invoke(func(cfg service.CareerEvaluationRunConfig, s *service.CareerEvaluationRunService, h *handler.CareerEvaluationRunHandler) {
		require.False(t, cfg.Enabled)
		require.NotNil(t, s)
		require.NotNil(t, h)
	}))
	// A model/projection switch alone cannot enable batch evaluation queries.
	require.False(t, provideCareerEvaluationRunConfig(&config.Config{CareerOpenViking: &config.CareerOpenVikingConfig{Enabled: true}}).Enabled)
	require.True(t, provideCareerEvaluationRunConfig(&config.Config{CareerEvaluationRuns: &config.CareerEvaluationRunConfig{Enabled: true}}).Enabled)
}
