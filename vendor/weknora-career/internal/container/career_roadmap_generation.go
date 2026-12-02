package container

import (
	"github.com/Tencent/WeKnora/internal/application/careerroadmapmodel"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"go.uber.org/dig"
	"time"
)

func provideCareerRoadmapGenerationConfig(cfg *config.Config) careerroadmapmodel.Config {
	var raw *config.CareerRoadmapGenerationConfig
	if cfg != nil {
		raw = cfg.CareerRoadmapGeneration
	}
	enabled, ids, seconds := raw.PrivateRoadmapGeneration()
	return careerroadmapmodel.Config{Enabled: enabled, AllowedModelIDs: ids, Timeout: time.Duration(seconds) * time.Second}
}

// Durable synchronous generation; no queue, autonomous retries or background model jobs.
func registerCareerRoadmapGeneration(c *dig.Container) {
	must(c.Provide(repository.NewCareerRoadmapGenerationRepository))
	must(c.Provide(provideCareerRoadmapGenerationConfig))
	must(c.Provide(func(repo interfaces.CareerRoadmapGenerationRepository, models *service.CareerPrivateModels, cfg careerroadmapmodel.Config) interfaces.CareerRoadmapGenerationService {
		return service.NewCareerRoadmapGenerationService(repo, models, cfg)
	}))
	must(c.Provide(handler.NewCareerRoadmapGenerationHandler))
}
