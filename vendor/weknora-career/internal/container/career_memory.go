package container

import (
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"go.uber.org/dig"
)

// Private manual memory only: no generator, model selection, queue or scheduler.
func registerCareerMemory(c *dig.Container) {
	must(c.Provide(repository.NewCareerMemoryRepository))
	must(c.Provide(service.NewCareerMemoryService))
	must(c.Provide(handler.NewCareerMemoryHandler))
}
