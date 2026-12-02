package config

// Local automatic deletion is independent of model/remote integration gates.
// Existing authorization can always be withdrawn when scheduling is disabled.
type CareerRetentionConfig struct {
	Enabled bool `yaml:"enabled" json:"enabled"`
}
