package container

import (
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"testing"
)

func TestCareerProjectionProductionBundleDefaultOffWithoutNetwork(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	require.NoError(t, c.Provide(func() *config.Config { return &config.Config{} }))
	registerCareerMemoryProjection(c)
	require.NoError(t, c.Invoke(func(w *service.CareerProjectionWorker, s *service.CareerProjectionService, h *handler.CareerProjectionHandler, r *careerProjectionRuntime) {
		require.False(t, w.Configured())
		require.False(t, w.Running())
		require.NotNil(t, s)
		require.NotNil(t, h)
		require.Nil(t, r.client)
		require.False(t, r.config.Enabled)
	}))
}
