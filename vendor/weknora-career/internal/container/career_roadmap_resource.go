package container

import (
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerresource"
	"go.uber.org/dig"
)

func provideCareerRoadmapResourceConfig(cfg *config.Config) config.CareerRoadmapResourceConfig {
	if cfg == nil || cfg.CareerRoadmapResources == nil {
		return config.CareerRoadmapResourceConfig{}
	}
	return *cfg.CareerRoadmapResources
}

// Manual plans remain independent from outbound address checking and its opt-in.
func registerCareerRoadmapResources(c *dig.Container) {
	must(c.Provide(provideCareerRoadmapResourceConfig))
	must(c.Provide(careerresource.New))
	must(c.Provide(service.NewCareerRoadmapResourceService))
	must(c.Provide(handler.NewCareerRoadmapResourceHandler))
}
