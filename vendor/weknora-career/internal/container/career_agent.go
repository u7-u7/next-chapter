package container

import (
	"time"

	model "github.com/Tencent/WeKnora/internal/application/careeragentmodel"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"go.uber.org/dig"
)

func provideCareerAgentConfig(cfg *config.Config) model.Config {
	var raw *config.CareerAgentConfig
	if cfg != nil {
		raw = cfg.CareerAgent
	}
	enabled, ids, seconds := raw.PrivateAgent()
	return model.Config{Enabled: enabled, AllowedModelIDs: ids, Timeout: time.Duration(seconds) * time.Second}
}
func registerCareerAgent(c *dig.Container) {
	must(c.Provide(provideCareerAgentConfig))
	must(c.Provide(repository.NewCareerAgentRepository))
	must(c.Provide(service.NewCareerAgentService))
	must(c.Provide(handler.NewCareerAgentHandler))
}
