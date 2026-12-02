package container

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"testing"
)

func TestCareerProposalReviewProductionConstructors(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	registerCareerProposalReview(c)
	called := false
	require.NoError(t, c.Invoke(func(repo interfaces.CareerProposalReviewRepository, service interfaces.CareerProposalReviewService, h *handler.CareerProposalReviewHandler, previews interfaces.CareerApprovedPreviewRepository, exporter interfaces.CareerApprovedExportService, exportHandler *handler.CareerApprovedExportHandler) {
		called = true
		require.NotNil(t, repo)
		require.NotNil(t, service)
		require.NotNil(t, h)
		require.NotNil(t, previews)
		require.NotNil(t, exporter)
		require.NotNil(t, exportHandler)
	}))
	require.True(t, called)
}
