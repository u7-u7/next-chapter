package container

import (
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"go.uber.org/dig"
)

func registerCareerPreferences(c *dig.Container) {
	must(c.Provide(repository.NewCareerPreferencesRepository))
	must(c.Provide(func(composition *service.CareerGenerationCapabilitiesService, interview interfaces.CareerInterviewGenerationService, roadmap interfaces.CareerRoadmapGenerationService, answer *service.CareerAnswerService, diagnosis *service.CareerDiagnosisService, research *service.CareerAgentService) interfaces.CareerPreferenceModelCatalog {
		return service.NewCareerPreferenceModelCatalog(composition, interview, roadmap, answer, diagnosis, research)
	}))
	must(c.Provide(service.NewCareerPreferencesService))
	must(c.Provide(handler.NewCareerPreferencesHandler))
}
