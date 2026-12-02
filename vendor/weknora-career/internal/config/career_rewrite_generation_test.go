package config

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCareerRewriteGenerationIndependentFailClosed(t *testing.T) {
	for _, v := range []*CareerRewriteGenerationConfig{nil, {}, {Enabled: true}, {Enabled: true, AllowedModelIDs: []string{"model"}, TimeoutSeconds: 31}, {Enabled: true, AllowedModelIDs: []string{"model"}, TimeoutSeconds: -1}, {Enabled: true, AllowedModelIDs: []string{" bad"}}, {Enabled: true, AllowedModelIDs: []string{"bad\n"}}} {
		on, ids, seconds := v.PrivateRewriteGeneration()
		require.False(t, on)
		require.Empty(t, ids)
		require.Equal(t, 30, seconds)
	}
	v := &CareerRewriteGenerationConfig{Enabled: true, AllowedModelIDs: []string{"model", "model"}}
	on, ids, seconds := v.PrivateRewriteGeneration()
	require.True(t, on)
	require.Equal(t, []string{"model"}, ids)
	require.Equal(t, 30, seconds)
	ids[0] = "changed"
	require.Equal(t, "model", v.AllowedModelIDs[0])
}
