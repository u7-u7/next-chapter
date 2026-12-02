package config

import "strings"

// CareerGenerationConfig is trusted deployment configuration. No environment or
// model discovery fallback enables private transmission. Empty/default is off.
type CareerGenerationConfig struct {
	Enabled         bool     `yaml:"enabled" json:"enabled"`
	AllowedModelIDs []string `yaml:"allowed_model_ids" json:"allowed_model_ids"`
	TimeoutSeconds  int      `yaml:"timeout_seconds" json:"timeout_seconds"`
}

// PrivateGeneration returns a bounded copied allowlist. Invalid configuration
// fails closed rather than silently widening private-data destinations.
func (c *CareerGenerationConfig) PrivateGeneration() (bool, []string, int) {
	if c == nil || !c.Enabled || len(c.AllowedModelIDs) == 0 || len(c.AllowedModelIDs) > 64 {
		return false, []string{}, 30
	}
	ids := make([]string, 0, len(c.AllowedModelIDs))
	seen := map[string]bool{}
	for _, id := range c.AllowedModelIDs {
		if id == "" || len(id) > 256 || strings.TrimSpace(id) != id || strings.ContainsAny(id, "\x00\r\n\t") {
			return false, []string{}, 30
		}
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	timeout := c.TimeoutSeconds
	if timeout == 0 {
		timeout = 30
	}
	if timeout < 1 || timeout > 30 {
		return false, []string{}, 30
	}
	return true, ids, timeout
}
