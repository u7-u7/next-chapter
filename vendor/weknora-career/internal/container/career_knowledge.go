package container

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"time"
)

func registerCareerKnowledge(c *dig.Container) {
	must(c.Provide(repository.NewCareerNativePrivateRepository))
	must(c.Provide(repository.NewCareerNativeIndexRepository))
	must(c.Provide(repository.NewCareerKnowledgeRepository))
	must(c.Provide(repository.NewCareerKnowledgeRangeRepository))
	must(c.Provide(service.NewCareerAgentTools))
	must(c.Provide(repository.NewCareerNativeIndexMaintenanceRepository))
	must(c.Provide(func(repo interfaces.CareerNativeIndexMaintenanceRepository, db *gorm.DB) *service.CareerNativeIndexMaintenance {
		if db == nil || db.Config == nil || db.Dialector == nil || db.Dialector.Name() != "postgres" {
			return service.NewCareerNativeIndexMaintenance(nil, time.Second)
		}
		return service.NewCareerNativeIndexMaintenance(repo, time.Second)
	}))
	must(c.Provide(func(cfg *config.Config) service.CareerKnowledgeConfig {
		var raw *config.CareerNativeIndexConfig
		if cfg != nil {
			raw = cfg.CareerNativeIndex
		}
		return service.CareerKnowledgeConfig{Enabled: raw.PrivateNativeIndex()}
	}))
	must(c.Provide(provideCareerKnowledgeService))
	must(c.Provide(handler.NewCareerKnowledgeHandler))
}

type careerKnowledgeServiceParams struct {
	dig.In
	Views       interfaces.CareerKnowledgeRepository
	Policies    interfaces.CareerNativePrivateRepository
	Index       interfaces.CareerNativeIndexRepository
	Maintenance *service.CareerNativeIndexMaintenance
	Config      service.CareerKnowledgeConfig
	Vector      interfaces.CareerVectorQueryService `optional:"true"`
	Answer      interfaces.CareerAnswerReadiness    `optional:"true"`
}

func provideCareerKnowledgeService(p careerKnowledgeServiceParams) interfaces.CareerKnowledgeService {
	return service.NewCareerKnowledgeService(p.Views, p.Policies, p.Index, p.Maintenance, p.Config, p.Vector, p.Answer)
}

// Cleanup deliberately starts independently of the retrieval enable flag.
func startCareerNativeIndexMaintenance(w *service.CareerNativeIndexMaintenance, cleaner interfaces.ResourceCleaner) {
	if !w.Configured() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = w.Run(ctx) }()
	cleaner.RegisterWithName("CareerNativeIndexMaintenance", func() error {
		cancel()
		select {
		case <-done:
			return nil
		case <-time.After(10 * time.Second):
			return errors.New("private index maintenance shutdown timed out")
		}
	})
}
