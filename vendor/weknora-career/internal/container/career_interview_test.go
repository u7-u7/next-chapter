package container

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"reflect"
	"testing"
)

func TestCareerInterviewProductionConstructors(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	registerCareerInterview(c)
	called := false
	require.NoError(t, c.Invoke(func(r interfaces.CareerInterviewRepository, s interfaces.CareerInterviewService, h *handler.CareerInterviewHandler) {
		called = true
		require.NotNil(t, r)
		require.NotNil(t, s)
		require.NotNil(t, h)
	}))
	require.True(t, called)
	api := reflect.TypeOf((*interfaces.CareerInterviewService)(nil)).Elem()
	require.Equal(t, 7, api.NumMethod())
	_, exposed := api.MethodByName("PreparedSources")
	require.False(t, exposed)
	_, exposed = api.MethodByName("AppendQuestion")
	require.False(t, exposed)
}
