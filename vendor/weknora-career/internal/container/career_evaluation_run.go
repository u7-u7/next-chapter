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
)

func provideCareerEvaluationRunConfig(cfg *config.Config) service.CareerEvaluationRunConfig {
	return service.CareerEvaluationRunConfig{Enabled: cfg != nil && cfg.CareerEvaluationRuns.PrivateEvaluationRuns()}
}

func registerCareerEvaluationRuns(c *dig.Container) {
	must(c.Provide(repository.NewCareerEvaluationRunRepository))
	must(c.Provide(provideCareerEvaluationRunConfig))
	must(c.Provide(func(repo interfaces.CareerEvaluationRunRepository, runtime *careerProjectionRuntime,
		worker *service.CareerProjectionWorker, queue interfaces.TaskEnqueuer, cfg service.CareerEvaluationRunConfig) *service.CareerEvaluationRunService {
		var remote service.CareerRecallRemote
		if runtime.client != nil {
			remote = runtime.client
		}
		return service.NewCareerEvaluationRunService(repo, remote, cfg, runtime.config, worker, service.EnqueueCareerEvaluationRun(queue))
	}))
	must(c.Provide(func(s *service.CareerEvaluationRunService) *handler.CareerEvaluationRunHandler {
		return handler.NewCareerEvaluationRunHandler(s)
	}))
}

func startCareerEvaluationRuns(s *service.CareerEvaluationRunService, cfg service.CareerEvaluationRunConfig, cleaner interfaces.ResourceCleaner) {
	if !cfg.Enabled || s == nil || cleaner == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = s.Run(ctx) }()
	cleaner.RegisterWithName("CareerEvaluationRuns", func() error {
		cancel()
		stop, end := context.WithTimeout(context.Background(), 10*time.Second)
		defer end()
		if err := s.Shutdown(stop); err != nil {
			return errors.New("private evaluation shutdown timed out")
		}
		select {
		case <-done:
			return nil
		case <-stop.Done():
			return errors.New("private evaluation shutdown timed out")
		}
	})
}
