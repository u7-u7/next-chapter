package container

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"testing"
)

func TestCareerSourceTextProductionConstructorsDoNotFetch(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	registerCareerSourceText(c)
	called := false
	require.NoError(t, c.Invoke(func(r interfaces.CareerSourceTextRepository, s interfaces.CareerSourceTextExportService, h *handler.CareerSourceTextHandler) {
		called = true
		require.NotNil(t, r)
		require.NotNil(t, s)
		require.NotNil(t, h)
	}))
	require.True(t, called)
}
