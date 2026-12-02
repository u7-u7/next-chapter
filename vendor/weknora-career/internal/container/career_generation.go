package container

import (
	"context"
	"fmt"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/application/careerrewritemodel"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"go.uber.org/dig"
)

func provideCareerGenerationConfig(cfg *config.Config) careercompositionmodel.Config {
	var raw *config.CareerGenerationConfig
	if cfg != nil {
		raw = cfg.CareerGeneration
	}
	enabled, ids, seconds := raw.PrivateGeneration()
	return careercompositionmodel.Config{Enabled: enabled, AllowedModelIDs: ids, Timeout: time.Duration(seconds) * time.Second}
}
func provideCareerRewriteGenerationConfig(cfg *config.Config) careerrewritemodel.Config {
	var raw *config.CareerRewriteGenerationConfig
	if cfg != nil {
		raw = cfg.CareerRewriteGeneration
	}
	enabled, ids, seconds := raw.PrivateRewriteGeneration()
	return careerrewritemodel.Config{Enabled: enabled, AllowedModelIDs: ids, Timeout: time.Duration(seconds) * time.Second}
}
func startCareerGenerationOperations(worker *service.CareerGenerationWorker, cfg careercompositionmodel.Config, rewrite careerrewritemodel.Config, cleaner interfaces.ResourceCleaner) {
	// Only start reconciliation here; the worker keeps each operation's model
	// allowlist separate and checks its own operation again before consumption.
	cfg.Enabled = cfg.Enabled || rewrite.Enabled
	startCareerGenerationReconciler(worker, cfg, cleaner)
}
func startCareerGenerationReconciler(worker *service.CareerGenerationWorker, cfg careercompositionmodel.Config, cleaner interfaces.ResourceCleaner) {
	if !cfg.Enabled || worker == nil || cleaner == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			call, stop := context.WithTimeout(ctx, 10*time.Second)
			_ = worker.Reconcile(call)
			stop()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	cleaner.RegisterWithName("CareerGenerationReconciler", func() error {
		cancel()
		select {
		case <-done:
			return nil
		case <-time.After(12 * time.Second):
			return fmt.Errorf("private generation reconciler shutdown timed out")
		}
	})
}

// Register the exact production graph as one unit so construction tests do not
// silently duplicate (and drift from) the application's registrations.
func registerCareerGeneration(container *dig.Container) {
	must(container.Provide(repository.NewCareerGenerationRepository))
	must(container.Provide(repository.NewCareerGenerationIntentRepository))
	must(container.Provide(provideCareerGenerationConfig))
	must(container.Provide(provideCareerRewriteGenerationConfig))
	must(container.Provide(func(repo interfaces.CareerGenerationRepository, models *service.CareerPrivateModels, queue interfaces.TaskEnqueuer, cfg careercompositionmodel.Config, rewrite careerrewritemodel.Config) *service.CareerGenerationWorker {
		return service.NewCareerGenerationWorker(repo, models, queue, cfg, rewrite)
	}))
	must(container.Provide(service.NewCareerGenerationHistoryService))
	must(container.Provide(handler.NewCareerGenerationHistoryHandler))
	must(container.Provide(func(intents interfaces.CareerGenerationIntentRepository, runs interfaces.CareerGenerationRepository, models *service.CareerPrivateModels, cfg careercompositionmodel.Config, rewrite careerrewritemodel.Config) *service.CareerGenerationConsentService {
		return service.NewCareerGenerationConsentService(intents, runs, models, cfg, rewrite)
	}))
	must(container.Provide(func(members interfaces.CareerRepository, models *service.CareerPrivateModels, cfg careercompositionmodel.Config, rewrite careerrewritemodel.Config) *service.CareerGenerationCapabilitiesService {
		return service.NewCareerGenerationCapabilitiesService(members, models, cfg, rewrite)
	}))
	must(container.Provide(func(s *service.CareerGenerationConsentService) *handler.CareerGenerationConsentHandler {
		return handler.NewCareerGenerationConsentHandler(s)
	}))
	must(container.Provide(func(s *service.CareerGenerationCapabilitiesService) *handler.CareerGenerationCapabilitiesHandler {
		return handler.NewCareerGenerationCapabilitiesHandler(s)
	}))
}
