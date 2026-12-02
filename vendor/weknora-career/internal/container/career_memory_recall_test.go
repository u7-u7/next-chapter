package container

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/gorm"
)

func TestCareerMemoryRecallProductionBundleDefaultOffWithoutNetwork(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	require.NoError(t, c.Provide(func() *config.Config { return &config.Config{} }))
	registerCareerMemoryProjection(c)
	registerCareerMemoryRecall(c)
	require.NoError(t, c.Invoke(func(s *service.CareerMemoryRecallService, h *handler.CareerMemoryRecallHandler, w *service.CareerProjectionWorker, r *careerProjectionRuntime) {
		require.NotNil(t, s)
		require.NotNil(t, h)
		require.False(t, w.Configured())
		require.Nil(t, r.client)
		ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "synthetic-owner"})
		caps, e := s.Capabilities(ctx)
		require.NoError(t, e)
		require.False(t, caps.Available)
		require.False(t, caps.RecallAvailable)
		require.Empty(t, caps.Destination)
	}))
}
