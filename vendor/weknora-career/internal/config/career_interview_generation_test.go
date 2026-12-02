package config

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPrivateInterviewConfigDefaultsAndFailClosed(t *testing.T) {
	for _, c := range []*CareerInterviewGenerationConfig{nil, {}, {Enabled: true}, {Enabled: true, AllowedModelIDs: []string{"model"}, TimeoutSeconds: -1}, {Enabled: true, AllowedModelIDs: []string{"model"}, TimeoutSeconds: 31}, {Enabled: true, AllowedModelIDs: []string{""}}, {Enabled: true, AllowedModelIDs: []string{" x"}}, {Enabled: true, AllowedModelIDs: []string{"x\n"}}, {Enabled: true, AllowedModelIDs: []string{string([]byte{255})}}} {
		enabled, ids, timeout := c.PrivateInterviewGeneration()
		require.False(t, enabled)
		require.Empty(t, ids)
		require.Equal(t, 30, timeout)
	}
	c := &CareerInterviewGenerationConfig{Enabled: true, AllowedModelIDs: []string{"m1", "m1", "m2"}}
	enabled, ids, timeout := c.PrivateInterviewGeneration()
	require.True(t, enabled)
	require.Equal(t, []string{"m1", "m2"}, ids)
	require.Equal(t, 30, timeout)
	ids[0] = "changed"
	require.Equal(t, "m1", c.AllowedModelIDs[0])
	c.TimeoutSeconds = 1
	enabled, _, timeout = c.PrivateInterviewGeneration()
	require.True(t, enabled)
	require.Equal(t, 1, timeout)
	c.AllowedModelIDs = make([]string, 65)
	enabled, _, _ = c.PrivateInterviewGeneration()
	require.False(t, enabled)
}
