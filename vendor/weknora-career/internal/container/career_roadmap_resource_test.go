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

func TestCareerRoadmapResourceProductionIndependentOptIn(t *testing.T) {
	for _, cfg := range []*config.Config{nil, {}, {CareerRoadmapGeneration: &config.CareerRoadmapGenerationConfig{Enabled: true, AllowedModelIDs: []string{"model-only"}}}} {
		require.False(t, provideCareerRoadmapResourceConfig(cfg).Enabled)
	}
	cfg := &config.Config{CareerRoadmapResources: &config.CareerRoadmapResourceConfig{Enabled: true}}
	require.True(t, provideCareerRoadmapResourceConfig(cfg).Enabled)
	c := dig.New()
	require.NoError(t, c.Provide(func() *config.Config { return cfg }))
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	registerCareerRoadmap(c)
	registerCareerRoadmapResources(c)
	require.NoError(t, c.Invoke(func(s interfaces.CareerRoadmapResourceService, h *handler.CareerRoadmapResourceHandler) {
		require.NotNil(t, s)
		require.NotNil(t, h)
	}))
}
