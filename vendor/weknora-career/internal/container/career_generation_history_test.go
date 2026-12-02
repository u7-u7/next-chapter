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

func TestCareerGenerationHistoryProductionConstructor(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *config.Config { return &config.Config{} }))
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	require.NoError(t, c.Provide(func() interfaces.ModelService { return &generationWiringModels{} }))
	require.NoError(t, c.Provide(func() interfaces.TaskEnqueuer { return &generationWiringQueue{} }))
	require.NoError(t, c.Provide(func() interfaces.CareerRepository { return &generationWiringMembers{} }))
	registerCareerCredentials(c)
	registerCareerGeneration(c)
	require.NoError(t, c.Invoke(func(s interfaces.CareerGenerationHistoryService, h *handler.CareerGenerationHistoryHandler) {
		require.NotNil(t, s)
		require.NotNil(t, h)
	}))
}
