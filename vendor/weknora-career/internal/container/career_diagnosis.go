package container

import (
	"context"
	model "github.com/Tencent/WeKnora/internal/application/careerdiagnosismodel"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"go.uber.org/dig"
	"time"
)

func provideCareerDiagnosisConfig(cfg *config.Config) model.Config {
	var raw *config.CareerDiagnosisConfig
	if cfg != nil {
		raw = cfg.CareerDiagnosis
	}
	enabled, ids, seconds := raw.PrivateGeneration()
	return model.Config{Enabled: enabled, AllowedModelIDs: ids, Timeout: time.Duration(seconds) * time.Second}
}
func registerCareerDiagnosis(c *dig.Container) {
	must(c.Provide(repository.NewCareerDiagnosisRepository))
	must(c.Provide(func(repo interfaces.CareerDiagnosisRepository, members interfaces.CareerRepository, models *service.CareerPrivateModels, queue interfaces.TaskEnqueuer, cfg model.Config) *service.CareerDiagnosisService {
		return service.NewCareerDiagnosisService(repo, members, models, queue, cfg)
	}))
	must(c.Provide(func(s *service.CareerDiagnosisService) interfaces.CareerDiagnosisService { return s }))
	must(c.Provide(handler.NewCareerDiagnosisHandler))
}
func startCareerDiagnosis(s *service.CareerDiagnosisService, cfg model.Config, cleaner interfaces.ResourceCleaner) {
	if !cfg.Enabled || s == nil || cleaner == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = s.Run(ctx) }()
	cleaner.RegisterWithName("CareerDiagnosis", func() error {
		cancel()
		stop, end := context.WithTimeout(context.Background(), 10*time.Second)
		defer end()
		if e := s.Shutdown(stop); e != nil {
			return e
		}
		select {
		case <-done:
			return nil
		case <-stop.Done():
			return stop.Err()
		}
	})
}
