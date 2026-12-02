package container

import (
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"go.uber.org/dig"
)

// Private manual evaluation only: no generator, model selection, queue or scheduler.
func registerCareerEvaluation(c *dig.Container) {
	must(c.Provide(repository.NewCareerEvaluationRepository))
	must(c.Provide(service.NewCareerEvaluationService))
	must(c.Provide(handler.NewCareerEvaluationHandler))
}
