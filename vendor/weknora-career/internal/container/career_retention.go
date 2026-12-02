package container

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"go.uber.org/dig"
	"gorm.io/gorm"
)

func registerCareerRetention(c *dig.Container) {
	must(c.Provide(func(cfg *config.Config) *config.CareerRetentionConfig {
		if cfg != nil && cfg.CareerRetention != nil {
			copied := *cfg.CareerRetention
			return &copied
		}
		return &config.CareerRetentionConfig{}
	}))
	must(c.Provide(repository.NewCareerRetentionRepository))
	must(c.Provide(service.NewCareerRetentionService))
	must(c.Provide(func(s *service.CareerRetentionService) interfaces.CareerRetentionService { return s }))
	must(c.Provide(handler.NewCareerRetentionHandler))
	must(c.Provide(func(repo interfaces.CareerRetentionRepository, cfg *config.CareerRetentionConfig, db *gorm.DB) *service.CareerRetentionMaintenance {
		if db == nil || db.Config == nil || db.Dialector == nil || db.Dialector.Name() != "postgres" {
			return service.NewCareerRetentionMaintenance(nil, cfg)
		}
		return service.NewCareerRetentionMaintenance(repo, cfg)
	}))
}

func startCareerRetentionMaintenance(w *service.CareerRetentionMaintenance, cleaner interfaces.ResourceCleaner) {
	if !w.Configured() || cleaner == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = w.Run(ctx) }()
	cleaner.RegisterWithName("CareerRetentionPrivacy", func() error {
		cancel()
		select {
		case <-done:
			return nil
		case <-time.After(10 * time.Second):
			return errors.New("private retention maintenance shutdown timed out")
		}
	})
}
