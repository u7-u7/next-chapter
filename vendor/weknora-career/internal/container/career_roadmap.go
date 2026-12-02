package container

import (
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"go.uber.org/dig"
)

// Manual planning remains independent; optional proposal generation is registered separately.
func registerCareerRoadmap(c *dig.Container) {
	must(c.Provide(repository.NewCareerRoadmapRepository))
	must(c.Provide(service.NewCareerRoadmapService))
	must(c.Provide(handler.NewCareerRoadmapHandler))
}
