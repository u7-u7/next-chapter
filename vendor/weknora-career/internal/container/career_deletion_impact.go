package container

import (
	"errors"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"go.uber.org/dig"
)

func provideCareerInterviewContextHistory(s interfaces.CareerInterviewGenerationService) (interfaces.CareerInterviewContextHistoryService, error) {
	h, ok := s.(interfaces.CareerInterviewContextHistoryService)
	if !ok {
		return nil, errors.New("private interview context history is unavailable")
	}
	return h, nil
}
func registerCareerDeletionImpact(c *dig.Container) {
	must(c.Provide(repository.NewCareerDeletionImpactRepository))
	must(c.Provide(service.NewCareerDeletionImpactService))
	must(c.Provide(handler.NewCareerDeletionImpactHandler))
	must(c.Provide(provideCareerInterviewContextHistory))
	must(c.Provide(handler.NewCareerInterviewContextHistoryHandler))
}
