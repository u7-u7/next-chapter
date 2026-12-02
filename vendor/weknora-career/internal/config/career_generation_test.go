package config

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCareerGenerationDefaultsFailClosed(t *testing.T) {
	for _, c := range []*CareerGenerationConfig{nil, {}, {Enabled: true}, {Enabled: true, AllowedModelIDs: []string{"bad\n"}}, {Enabled: true, AllowedModelIDs: []string{"model"}, TimeoutSeconds: 31}} {
		on, ids, _ := c.PrivateGeneration()
		require.False(t, on)
		require.Empty(t, ids)
	}
	c := &CareerGenerationConfig{Enabled: true, AllowedModelIDs: []string{"a", "a", "b"}}
	on, ids, timeout := c.PrivateGeneration()
	require.True(t, on)
	require.Equal(t, []string{"a", "b"}, ids)
	require.Equal(t, 30, timeout)
	ids[0] = "changed"
	require.Equal(t, "a", c.AllowedModelIDs[0])
}

func TestCareerEmbeddingIndependentDefaultsAndCopiedAllowlist(t *testing.T) {
	for _, c := range []*CareerEmbeddingConfig{nil, {}, {Enabled: true}, {Enabled: true, AllowedModelIDs: []string{"bad\u0007"}}, {Enabled: true, AllowedModelIDs: []string{string([]byte{0xff})}}, {Enabled: true, AllowedModelIDs: []string{"a"}, TimeoutSeconds: 31}} {
		enabled, ids, _ := c.PrivateEmbedding()
		require.False(t, enabled)
		require.Empty(t, ids)
	}
	c := &CareerEmbeddingConfig{Enabled: true, AllowedModelIDs: []string{"a", "a", "b"}}
	enabled, ids, seconds := c.PrivateEmbedding()
	require.True(t, enabled)
	require.Equal(t, []string{"a", "b"}, ids)
	require.Equal(t, 30, seconds)
	ids[0] = "changed"
	require.Equal(t, "a", c.AllowedModelIDs[0])
}
