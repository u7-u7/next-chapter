package container

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"time"
)

func registerCareerMemoryRecall(c *dig.Container) {
	must(c.Provide(repository.NewCareerMemoryRecallRepository))
	must(c.Provide(func(repo interfaces.CareerMemoryRecallRepository, db *gorm.DB) *service.CareerRecallMaintenance {
		if db == nil || db.Config == nil || db.Dialector == nil || db.Dialector.Name() != "postgres" {
			return service.NewCareerRecallMaintenance(nil)
		}
		return service.NewCareerRecallMaintenance(repo)
	}))
	must(c.Provide(func(repo interfaces.CareerMemoryRecallRepository, r *careerProjectionRuntime, w *service.CareerProjectionWorker) *service.CareerMemoryRecallService {
		var remote service.CareerRecallRemote
		if r.client != nil {
			remote = r.client
		}
		return service.NewCareerMemoryRecallService(repo, remote, r.config, w)
	}))
	must(c.Provide(handler.NewCareerMemoryRecallHandler))
}

func startCareerRecallMaintenance(w *service.CareerRecallMaintenance, cleaner interfaces.ResourceCleaner) {
	if !w.Configured() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = w.Run(ctx) }()
	cleaner.RegisterWithName("CareerMemoryRecallPrivacy", func() error {
		cancel()
		select {
		case <-done:
			return nil
		case <-time.After(10 * time.Second):
			return errors.New("private recall maintenance shutdown timed out")
		}
	})
}
