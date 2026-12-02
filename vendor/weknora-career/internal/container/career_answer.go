package container

import (
	"context"
	"errors"
	"time"

	model "github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"go.uber.org/dig"
	"gorm.io/gorm"
)

func provideCareerAnswerConfig(cfg *config.Config) model.Config {
	var raw *config.CareerAnswerConfig
	if cfg != nil {
		raw = cfg.CareerAnswer
	}
	enabled, ids, seconds := raw.PrivateAnswer()
	out := model.Config{Enabled: enabled, AllowedModelIDs: ids, Timeout: time.Duration(seconds) * time.Second}
	if !enabled || len(raw.EstimateRates) == 0 {
		return out
	}
	out.EstimateRates = make(map[string]types.CareerAnswerUnitRate)
	for _, id := range ids {
		v, ok := raw.EstimateRates[id]
		if !ok || v.PromptMicrosPerMillion == nil || v.CompletionMicrosPerMillion == nil {
			continue
		}
		rate := types.CareerAnswerUnitRate{
			Currency: v.Currency, PromptMicrosPerMillion: *v.PromptMicrosPerMillion,
			CompletionMicrosPerMillion: *v.CompletionMicrosPerMillion,
		}
		if rate.Valid() {
			out.EstimateRates[id] = rate
		}
	}
	return out
}
func registerCareerAnswers(c *dig.Container) {
	must(c.Provide(provideCareerAnswerConfig))
	must(c.Provide(repository.NewCareerAnswerRepository))
	must(c.Provide(func(r interfaces.CareerAnswerRepository, m *service.CareerPrivateModels, c model.Config) interfaces.CareerAnswerReadiness {
		return service.NewCareerAnswerReadiness(r, m, c)
	}))
	must(c.Provide(service.NewCareerAnswerService))
	must(c.Provide(handler.NewCareerAnswerHandler))
}

func startCareerAnswerExpiry(repo interfaces.CareerAnswerRepository, db *gorm.DB, cleaner interfaces.ResourceCleaner) {
	if db == nil || db.Dialector == nil || db.Dialector.Name() != "postgres" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for {
			_, _ = repo.SettleExpiredSending(ctx)
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	cleaner.RegisterWithName("CareerAnswerExpiry", func() error {
		cancel()
		select {
		case <-done:
			return nil
		case <-time.After(10 * time.Second):
			return errors.New("private answer expiry shutdown timed out")
		}
	})
}
