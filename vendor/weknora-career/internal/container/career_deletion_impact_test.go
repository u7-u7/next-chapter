package container

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"testing"
)

func TestCareerDeletionImpactConstructorsDoNotDeleteOrFetch(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	registerCareerDeletionImpact(c)
	called := false
	require.NoError(t, c.Invoke(func(r interfaces.CareerDeletionImpactRepository, s interfaces.CareerDeletionImpactService, h *handler.CareerDeletionImpactHandler) {
		called = true
		require.NotNil(t, r)
		require.NotNil(t, s)
		require.NotNil(t, h)
	}))
	require.True(t, called)
}
func TestCareerContextHistoryProviderFailsClosedWithoutImplementation(t *testing.T) {
	h, e := provideCareerInterviewContextHistory(nil)
	require.Error(t, e)
	require.Nil(t, h)
}
