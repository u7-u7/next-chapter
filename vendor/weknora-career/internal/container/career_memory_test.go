package container

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"testing"
)

func TestCareerMemoryProductionConstructorsNeedNoModelOrQueue(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	registerCareerMemory(c)
	require.NoError(t, c.Invoke(func(repo interfaces.CareerMemoryRepository, s interfaces.CareerMemoryService, h *handler.CareerMemoryHandler) {
		require.NotNil(t, repo)
		require.NotNil(t, s)
		require.NotNil(t, h)
	}))
}
