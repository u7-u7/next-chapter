package container

import (
	"context"
	agent "github.com/Tencent/WeKnora/internal/application/careeragentmodel"
	answer "github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"testing"
)

func TestCareerKnowledgeProductionConstructorsDefaultOff(t *testing.T) {
	t.Setenv("CAREER_NATIVE_INDEX_ENABLED", "")
	c := dig.New()
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	require.NoError(t, c.Provide(func() *config.Config { return &config.Config{} }))
	registerCareerKnowledge(c)
	require.NoError(t, c.Invoke(func(s interfaces.CareerKnowledgeService, h *handler.CareerKnowledgeHandler, w *service.CareerNativeIndexMaintenance, cfg service.CareerKnowledgeConfig) {
		require.NotNil(t, s)
		require.NotNil(t, h)
		require.False(t, w.Configured())
		require.False(t, w.Running())
		require.False(t, cfg.Enabled)
	}))
	for _, value := range []struct {
		raw  string
		want bool
	}{{"true", true}, {"false", false}, {"invalid", false}} {
		t.Setenv("CAREER_NATIVE_INDEX_ENABLED", value.raw)
		require.Equal(t, value.want, (&config.CareerNativeIndexConfig{Enabled: true}).PrivateNativeIndex())
	}
}

func TestCareerAgentProductionBundleIndependentOptInAndNoCycle(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *config.Config {
		return &config.Config{CareerAnswer: &config.CareerAnswerConfig{Enabled: true, AllowedModelIDs: []string{"direct-only"}}, CareerEmbedding: &config.CareerEmbeddingConfig{Enabled: true, AllowedModelIDs: []string{"embedding-only"}}}
	}))
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	require.NoError(t, c.Provide(func() interfaces.ModelService { return &generationWiringModels{} }))
	registerCareerCredentials(c)
	registerCareerKnowledge(c)
	require.NoError(t, c.Invoke(func(s *service.CareerAgentService, h *handler.CareerAgentHandler, cfg agent.Config) {
		require.NotNil(t, s)
		require.NotNil(t, h)
		require.False(t, cfg.Enabled)
		ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
		v, e := s.Capabilities(ctx)
		require.NoError(t, e)
		require.False(t, v.Available)
		require.Equal(t, "disabled", v.Reason)
	}))
	for _, raw := range []*config.CareerAgentConfig{nil, {}, {Enabled: true, AllowedModelIDs: []string{}}, {Enabled: true, AllowedModelIDs: []string{"bad\nID"}}, {Enabled: true, AllowedModelIDs: []string{"ok"}, TimeoutSeconds: 31}} {
		enabled, ids, _ := raw.PrivateAgent()
		require.False(t, enabled)
		require.Empty(t, ids)
	}
	raw := &config.CareerAgentConfig{Enabled: true, AllowedModelIDs: []string{"synthetic"}}
	enabled, ids, seconds := raw.PrivateAgent()
	require.True(t, enabled)
	require.Equal(t, 30, seconds)
	ids[0] = "changed"
	require.Equal(t, "synthetic", raw.AllowedModelIDs[0])
}

func TestCareerAnswerProductionBundleIndependentOptInAndNoNetwork(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *config.Config {
		return &config.Config{CareerEmbedding: &config.CareerEmbeddingConfig{Enabled: true, AllowedModelIDs: []string{"embedding-only"}}}
	}))
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	require.NoError(t, c.Provide(func() interfaces.ModelService { return &generationWiringModels{} }))
	registerCareerCredentials(c)
	registerCareerKnowledge(c)
	require.NoError(t, c.Invoke(func(s *service.CareerAnswerService, h *handler.CareerAnswerHandler, cfg answer.Config, tools *service.CareerAgentTools, ready interfaces.CareerAnswerReadiness) {
		require.NotNil(t, s)
		require.NotNil(t, h)
		require.NotNil(t, tools)
		require.NotNil(t, ready)
		require.False(t, cfg.Enabled)
		ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
		v, e := s.Capabilities(ctx)
		require.NoError(t, e)
		require.False(t, v.Available)
		require.Equal(t, "disabled", v.Reason)
	}))
	for _, raw := range []*config.CareerAnswerConfig{nil, {}, {Enabled: true, AllowedModelIDs: []string{}}, {Enabled: true, AllowedModelIDs: []string{"bad\nID"}}, {Enabled: true, AllowedModelIDs: []string{"ok"}, TimeoutSeconds: 31}} {
		enabled, ids, _ := raw.PrivateAnswer()
		require.False(t, enabled)
		require.Empty(t, ids)
	}
	raw := &config.CareerAnswerConfig{Enabled: true, AllowedModelIDs: []string{"synthetic"}}
	enabled, ids, seconds := raw.PrivateAnswer()
	require.True(t, enabled)
	require.Equal(t, 30, seconds)
	ids[0] = "changed"
	require.Equal(t, "synthetic", raw.AllowedModelIDs[0])
	free, output := int64(0), int64(2_000_000)
	raw.AllowedModelIDs = append(raw.AllowedModelIDs, "unpriced")
	raw.EstimateRates = map[string]config.CareerAnswerRate{
		"synthetic": {Currency: "USD", PromptMicrosPerMillion: &free, CompletionMicrosPerMillion: &output},
		"unpriced":  {Currency: "USD", PromptMicrosPerMillion: &free},
		"excluded":  {Currency: "USD", PromptMicrosPerMillion: &free, CompletionMicrosPerMillion: &output},
	}
	rates := provideCareerAnswerConfig(&config.Config{CareerAnswer: raw}).EstimateRates
	require.Len(t, rates, 1)
	require.EqualValues(t, 0, rates["synthetic"].PromptMicrosPerMillion)
	output = 3_000_000
	require.EqualValues(t, 2_000_000, rates["synthetic"].CompletionMicrosPerMillion)
}

func TestCareerEmbeddingProductionConstructorsStayIndependentAndOff(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *config.Config {
		return &config.Config{CareerNativeIndex: &config.CareerNativeIndexConfig{Enabled: true}}
	}))
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	require.NoError(t, c.Provide(func() interfaces.ModelService { return &generationWiringModels{} }))
	registerCareerCredentials(c)
	require.NoError(t, c.Invoke(func(s interfaces.CareerEmbeddingService, h *handler.CareerEmbeddingHandler, cfg service.CareerEmbeddingConfig) {
		require.NotNil(t, s)
		require.NotNil(t, h)
		require.False(t, cfg.Enabled)
		require.Empty(t, cfg.AllowedModelIDs)
	}))
}

func TestCareerVectorQueryProductionBundleConstructsWithoutNetwork(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *config.Config { return &config.Config{} }))
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	require.NoError(t, c.Provide(func() interfaces.ModelService { return &generationWiringModels{} }))
	registerCareerCredentials(c)
	registerCareerKnowledge(c)
	require.NoError(t, c.Invoke(func(q interfaces.CareerVectorQueryService, h *handler.CareerVectorQueryHandler, k interfaces.CareerKnowledgeService) {
		require.NotNil(t, q)
		require.NotNil(t, h)
		require.NotNil(t, k)
	}))
}
