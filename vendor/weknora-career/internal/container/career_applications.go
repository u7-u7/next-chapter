package container

import (
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"go.uber.org/dig"
)

func registerCareerApplications(c *dig.Container) {
	must(c.Provide(repository.NewCareerApplicationRepository))
	must(c.Provide(service.NewCareerApplicationService))
	must(c.Provide(handler.NewCareerApplicationHandler))
}
