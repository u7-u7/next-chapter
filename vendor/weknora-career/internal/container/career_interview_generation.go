package container

import (
	"context"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewruntime"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/router"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/hibiken/asynq"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"time"
)

func provideCareerInterviewGenerationConfig(cfg *config.Config) careerinterviewmodel.Config {
	var raw *config.CareerInterviewGenerationConfig
	if cfg != nil {
		raw = cfg.CareerInterviewGeneration
	}
	enabled, ids, seconds := raw.PrivateInterviewGeneration()
	return careerinterviewmodel.Config{Enabled: enabled, AllowedModelIDs: ids, Timeout: time.Duration(seconds) * time.Second}
}

type careerInterviewRuntimeParams struct {
	dig.In
	Repo   interfaces.CareerInterviewGenerationRepository
	Models *service.CareerPrivateModels
	Config *config.Config
	Queue  interfaces.TaskEnqueuer
	Bundle router.CareerAsyncQueue `optional:"true"`
}

func provideCareerInterviewRuntime(p careerInterviewRuntimeParams) *careerinterviewruntime.Runtime {
	var raw *config.CareerInterviewGenerationConfig
	if p.Config != nil {
		raw = p.Config.CareerInterviewGeneration
	}
	var client *asynq.Client
	var probe careerinterviewruntime.Probe
	// Matching pointer proves health probes target the exact same underlying pool,
	// not a second Redis instance inferred from matching environment variables.
	if native, ok := p.Queue.(*asynq.Client); ok && native != nil && p.Bundle != nil && p.Bundle.Client() == native {
		client = native
		probe = p.Bundle.Probe
	}
	return careerinterviewruntime.New(p.Repo, p.Models, client, probe, raw)
}
func provideCareerInterviewService(repo interfaces.CareerInterviewGenerationRepository, sessions interfaces.CareerInterviewRepository, members interfaces.CareerRepository, models *service.CareerPrivateModels, cfg careerinterviewmodel.Config, runtime *careerinterviewruntime.Runtime) interfaces.CareerInterviewGenerationService {
	return service.NewCareerInterviewGenerationServiceWithReadiness(repo, sessions, members, models, cfg, runtime.Ready)
}
func provideCareerAsyncQueueBundle(cleaner interfaces.ResourceCleaner) (*router.CareerAsyncQueueBundle, error) {
	bundle, err := router.NewCareerAsyncQueueBundle()
	if err != nil {
		return nil, err
	}
	if cleaner == nil {
		_ = bundle.Close()
		return nil, careerinterviewruntime.ErrUnavailable
	}
	cleaner.RegisterWithName("NativeAsyncQueuePool", bundle.Close)
	return bundle, nil
}
func startCareerInterviewRuntime(runtime *careerinterviewruntime.Runtime, cleaner interfaces.ResourceCleaner) {
	if runtime == nil || cleaner == nil {
		return
	}
	// Runtime starts no goroutine for policy OFF / Lite / missing native probe.
	// Register after bundle creation so reverse-order cleanup drains runtime first.
	cleaner.RegisterWithName("CareerInterviewRuntime", func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		return runtime.Stop(ctx)
	})
	_ = runtime.Start(context.Background())
}

type careerInterviewRepositoryParams struct {
	dig.In
	DB         *gorm.DB
	Projection *careerProjectionRuntime `optional:"true"`
}

func provideCareerInterviewRepository(p careerInterviewRepositoryParams) interfaces.CareerInterviewGenerationRepository {
	recipient := ""
	if p.Projection != nil && p.Projection.config.Enabled {
		recipient = p.Projection.config.RecipientDigest
	}
	return repository.NewCareerInterviewGenerationRepositoryWithProjection(p.DB, recipient)
}

func registerCareerInterviewGeneration(c *dig.Container) {
	must(c.Provide(provideCareerInterviewRepository))
	must(c.Provide(provideCareerInterviewGenerationConfig))
	must(c.Provide(provideCareerInterviewRuntime))
	must(c.Provide(provideCareerInterviewService))
	must(c.Provide(handler.NewCareerInterviewGenerationHandler))
}
