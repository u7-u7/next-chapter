package container

import (
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"go.uber.org/dig"
)

// Review/export never enqueue work or call a model. Exports stay private in memory.
func registerCareerProposalReview(c *dig.Container) {
	must(c.Provide(repository.NewCareerProposalReviewRepository))
	must(c.Provide(service.NewCareerProposalReviewService))
	must(c.Provide(handler.NewCareerProposalReviewHandler))
	must(c.Provide(repository.NewCareerApprovedPreviewRepository))
	must(c.Provide(service.NewCareerApprovedExportService))
	must(c.Provide(handler.NewCareerApprovedExportHandler))
}
