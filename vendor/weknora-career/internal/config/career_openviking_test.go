package config

import (
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCareerProjectionConfigurationOffSecretsAndDeploymentFence(t *testing.T) {
	var absent *CareerOpenVikingConfig
	enabled, address, digest, key, e := absent.PrivateProjection()
	require.NoError(t, e)
	require.False(t, enabled)
	require.Empty(t, address)
	require.Empty(t, digest)
	require.Empty(t, key)
	path := filepath.Join(t.TempDir(), "key")
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("S", 48)+"\n"), 0600))
	t.Setenv("CAREER_OPENVIKING_KEY_FILE", path)
	cfg := CareerOpenVikingConfig{Enabled: true, Address: "http://127.0.0.1:18105/", DeploymentID: "15e70d46-01ef-437f-a3d3-24aa4c4286cd"}
	enabled, address, first, _, e := cfg.PrivateProjection()
	require.NoError(t, e)
	require.True(t, enabled)
	require.Equal(t, "http://127.0.0.1:18105", address)
	require.Len(t, first, 64)
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("R", 48)), 0600))
	_, _, rotated, _, e := cfg.PrivateProjection()
	require.NoError(t, e)
	require.Equal(t, first, rotated, "same deployment key rotation retains cleanup responsibility")
	cfg.Enabled = false
	enabled, _, _, key, e = cfg.PrivateProjection()
	require.NoError(t, e)
	require.False(t, enabled)
	require.NotEmpty(t, key, "operator pause preserves cleanup credentials")
	cfg.DeploymentID = "8d73e8ab-a2e3-46f1-9ce6-3c5c90b832ac"
	_, _, other, _, e := cfg.PrivateProjection()
	require.NoError(t, e)
	require.NotEqual(t, first, other)
	for _, address := range []string{"http://localhost:18105", "http://example.invalid", "https://user:secret@example.invalid", "https://example.invalid/path", "https://example.invalid?key=secret"} {
		cfg.Address = address
		_, _, _, _, e = cfg.PrivateProjection()
		require.ErrorIs(t, e, ErrCareerOpenVikingConfig)
	}
	cfg.Address = "https://example.invalid"
	require.NoError(t, os.Chmod(path, 0644))
	_, _, _, _, e = cfg.PrivateProjection()
	require.ErrorIs(t, e, ErrCareerOpenVikingConfig)
	require.NoError(t, os.Chmod(path, 0600))
	link := path + ".link"
	require.NoError(t, os.Symlink(path, link))
	t.Setenv("CAREER_OPENVIKING_KEY_FILE", link)
	_, _, _, _, e = cfg.PrivateProjection()
	require.ErrorIs(t, e, ErrCareerOpenVikingConfig)
}
