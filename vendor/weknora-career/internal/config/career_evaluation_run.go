package config

// Retrieval comparison has a separate default-off gate. Enabling projections or
// document retrieval alone never authorizes a batch of evaluation queries.
type CareerEvaluationRunConfig struct {
	Enabled bool `yaml:"enabled" json:"enabled"`
}

func (c *CareerEvaluationRunConfig) PrivateEvaluationRuns() bool {
	return c != nil && c.Enabled
}
