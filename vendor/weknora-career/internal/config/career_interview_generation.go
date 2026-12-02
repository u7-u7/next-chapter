package config

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// CareerInterviewGenerationConfig is separate trusted deployment configuration.
// Nothing in composition, model discovery or an HTTP request enables it.
type CareerInterviewGenerationConfig struct {
	Enabled         bool     `yaml:"enabled" json:"enabled"`
	AllowedModelIDs []string `yaml:"allowed_model_ids" json:"allowed_model_ids"`
	TimeoutSeconds  int      `yaml:"timeout_seconds" json:"timeout_seconds"`
}

// PrivateInterviewGeneration returns a detached allowlist. A nil/disabled config
// is off. Zero timeout is the documented default 30s; other out-of-range values
// fail closed, never silently clamp or broaden the allowed models.
func (c *CareerInterviewGenerationConfig) PrivateInterviewGeneration() (bool, []string, int) {
	if c == nil || !c.Enabled || len(c.AllowedModelIDs) == 0 || len(c.AllowedModelIDs) > 64 {
		return false, []string{}, 30
	}
	timeout := c.TimeoutSeconds
	if timeout == 0 {
		timeout = 30
	}
	if timeout < 1 || timeout > 30 {
		return false, []string{}, 30
	}
	ids := make([]string, 0, len(c.AllowedModelIDs))
	seen := map[string]bool{}
	for _, id := range c.AllowedModelIDs {
		if id == "" || len(id) > 256 || !utf8.ValidString(id) || strings.TrimSpace(id) != id || strings.IndexFunc(id, unicode.IsControl) >= 0 {
			return false, []string{}, 30
		}
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	return true, ids, timeout
}
