package config

import (
	"strings"
	"unicode"
)

// Text rewriting is independent from ordering and is disabled by default.
type CareerRewriteGenerationConfig struct {
	Enabled         bool     `yaml:"enabled" json:"enabled"`
	AllowedModelIDs []string `yaml:"allowed_model_ids" json:"allowed_model_ids"`
	TimeoutSeconds  int      `yaml:"timeout_seconds" json:"timeout_seconds"`
}

func (c *CareerRewriteGenerationConfig) PrivateRewriteGeneration() (bool, []string, int) {
	if c == nil || !c.Enabled || len(c.AllowedModelIDs) == 0 || len(c.AllowedModelIDs) > 64 {
		return false, []string{}, 30
	}
	seconds := c.TimeoutSeconds
	if seconds == 0 {
		seconds = 30
	}
	if seconds < 1 || seconds > 30 {
		return false, []string{}, 30
	}
	ids := make([]string, 0, len(c.AllowedModelIDs))
	seen := map[string]bool{}
	for _, id := range c.AllowedModelIDs {
		if id == "" || len(id) > 256 || strings.TrimSpace(id) != id || strings.ContainsFunc(id, unicode.IsControl) {
			return false, []string{}, 30
		}
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	return true, ids, seconds
}
