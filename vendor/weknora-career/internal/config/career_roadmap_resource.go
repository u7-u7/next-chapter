package config

// Resource requests are a separate opt-in from model generation. Limits and
// public-address checks are fixed in code; no tenant can disable those guards.
type CareerRoadmapResourceConfig struct {
	Enabled bool `yaml:"enabled" json:"enabled"`
}
