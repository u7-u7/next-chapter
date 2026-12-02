package container

import (
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"go.uber.org/dig"
)

func registerCareerSourceText(c *dig.Container) {
	must(c.Provide(repository.NewCareerSourceTextRepository))
	must(c.Provide(service.NewCareerSourceTextExportService))
	must(c.Provide(handler.NewCareerSourceTextHandler))
}
