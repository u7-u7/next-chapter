package container

import (
	"github.com/Tencent/WeKnora/internal/application/careeragentmodel"
	"github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/application/careerdiagnosismodel"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/application/careerrewritemodel"
	"github.com/Tencent/WeKnora/internal/application/careerroadmapmodel"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"go.uber.org/dig"
	"time"
)

func provideCareerEmbeddingConfig(cfg *config.Config) service.CareerEmbeddingConfig {
	var raw *config.CareerEmbeddingConfig
	if cfg != nil {
		raw = cfg.CareerEmbedding
	}
	enabled, ids, seconds := raw.PrivateEmbedding()
	return service.CareerEmbeddingConfig{Enabled: enabled, AllowedModelIDs: ids, Timeout: time.Duration(seconds) * time.Second}
}

func registerCareerCredentials(c *dig.Container) {
	registerCareerAnswers(c)
	registerCareerAgent(c)
	must(c.Provide(provideCareerEmbeddingConfig))
	must(c.Provide(provideCareerDiagnosisConfig))
	must(c.Provide(repository.NewCareerCredentialRepository))
	must(c.Provide(service.NewCareerPrivateModels))
	// Discovery is the union of enabled purposes. Each sender keeps its own
	// switch and model allowlist after the credential is configured.
	must(c.Provide(func(repo interfaces.CareerCredentialRepository, native interfaces.ModelService, composition careercompositionmodel.Config, interview careerinterviewmodel.Config, roadmap careerroadmapmodel.Config, embedding service.CareerEmbeddingConfig, answer careeranswermodel.Config, rewrite careerrewritemodel.Config, diagnosis careerdiagnosismodel.Config, research careeragentmodel.Config) interfaces.CareerCredentialService {
		return service.NewCareerCredentialService(repo, native, composition, interview, roadmap, embedding, answer, rewrite, diagnosis, research)
	}))
	must(c.Provide(handler.NewCareerCredentialHandler))
	must(c.Provide(repository.NewCareerEmbeddingRepository))
	must(c.Provide(service.NewCareerEmbeddingService))
	must(c.Provide(handler.NewCareerEmbeddingHandler))
	must(c.Provide(repository.NewCareerVectorQueryRepository))
	must(c.Provide(service.NewCareerVectorQueryService))
	must(c.Provide(handler.NewCareerVectorQueryHandler))
}
