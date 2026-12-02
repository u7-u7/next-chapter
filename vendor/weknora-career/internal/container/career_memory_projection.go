package container

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeropenviking"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"time"
)

type careerProjectionRuntime struct {
	client *careeropenviking.Client
	config service.CareerProjectionConfig
}

func provideCareerProjectionRuntime(cfg *config.Config) (*careerProjectionRuntime, error) {
	var raw *config.CareerOpenVikingConfig
	if cfg != nil {
		raw = cfg.CareerOpenViking
	}
	enabled, address, digest, key, e := raw.PrivateProjection()
	if e != nil {
		return nil, e
	}
	out := &careerProjectionRuntime{}
	if address == "" {
		return out, nil
	}
	out.client, e = careeropenviking.New(address, key, 5*time.Second)
	if e != nil {
		return nil, config.ErrCareerOpenVikingConfig
	}
	out.config = service.CareerProjectionConfig{Enabled: enabled, Destination: address, RecipientDigest: digest}
	return out, nil
}
func registerCareerMemoryProjection(c *dig.Container) {
	must(c.Provide(repository.NewCareerMemoryProjectionRepository))
	must(c.Provide(provideCareerProjectionRuntime))
	must(c.Provide(func(r interfaces.CareerMemoryProjectionRepository, runtime *careerProjectionRuntime, db *gorm.DB) *service.CareerProjectionWorker {
		if runtime.client == nil || db == nil || db.Config == nil || db.Dialector == nil || db.Dialector.Name() != "postgres" {
			return service.NewCareerProjectionWorker(nil, nil, "", false)
		}
		return service.NewCareerProjectionWorker(r, runtime.client, runtime.config.RecipientDigest, runtime.config.Enabled)
	}))
	must(c.Provide(func(r interfaces.CareerMemoryProjectionRepository, runtime *careerProjectionRuntime, w *service.CareerProjectionWorker) *service.CareerProjectionService {
		return service.NewCareerProjectionService(r, runtime.config, w)
	}))
	must(c.Provide(handler.NewCareerProjectionHandler))
}
func startCareerProjectionWorker(w *service.CareerProjectionWorker, runtime *careerProjectionRuntime, cleaner interfaces.ResourceCleaner) {
	if !w.Configured() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = w.Run(ctx) }()
	cleaner.RegisterWithName("CareerMemoryProjection", func() error {
		cancel()
		select {
		case <-done:
			runtime.client.Close()
			return nil
		case <-time.After(10 * time.Second):
			return errors.New("private memory projection shutdown timed out")
		}
	})
}
