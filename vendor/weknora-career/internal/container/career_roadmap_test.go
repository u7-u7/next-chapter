package container

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"testing"
)

func TestCareerRoadmapProductionConstructorsNeedNoModelOrQueue(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	registerCareerRoadmap(c)
	require.NoError(t, c.Invoke(func(repo interfaces.CareerRoadmapRepository, s interfaces.CareerRoadmapService, h *handler.CareerRoadmapHandler) {
		require.NotNil(t, repo)
		require.NotNil(t, s)
		require.NotNil(t, h)
	}))
}
