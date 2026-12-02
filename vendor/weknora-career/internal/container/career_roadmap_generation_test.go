package container

import (
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestCareerRoadmapGenerationConfigSeparateAndDisabled(t *testing.T) {
	for _, cfg := range []*config.Config{nil, {}, {CareerInterviewGeneration: &config.CareerInterviewGenerationConfig{Enabled: true, AllowedModelIDs: []string{"interview-only"}}}} {
		got := provideCareerRoadmapGenerationConfig(cfg)
		require.False(t, got.Enabled)
		require.Empty(t, got.AllowedModelIDs)
		require.Equal(t, 30*time.Second, got.Timeout)
	}
	cfg := &config.Config{CareerRoadmapGeneration: &config.CareerRoadmapGenerationConfig{Enabled: true, AllowedModelIDs: []string{"roadmap-only"}, TimeoutSeconds: 5}}
	got := provideCareerRoadmapGenerationConfig(cfg)
	require.True(t, got.Enabled)
	require.Equal(t, []string{"roadmap-only"}, got.AllowedModelIDs)
	require.Equal(t, 5*time.Second, got.Timeout)
	got.AllowedModelIDs[0] = "changed"
	require.Equal(t, "roadmap-only", cfg.CareerRoadmapGeneration.AllowedModelIDs[0])
}
