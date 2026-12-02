package container

import (
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"go.uber.org/dig"
)

func registerCareerInterview(c *dig.Container) {
	must(c.Provide(repository.NewCareerInterviewRepository))
	must(c.Provide(service.NewCareerInterviewService))
	must(c.Provide(handler.NewCareerInterviewHandler))
}
