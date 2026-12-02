package config

// Answer transmission is independently opted in; query embedding consent and
// other generation switches must never implicitly enable private chat.
type CareerAnswerConfig struct {
	Enabled         bool                        `yaml:"enabled" json:"enabled"`
	AllowedModelIDs []string                    `yaml:"allowed_model_ids" json:"allowed_model_ids"`
	TimeoutSeconds  int                         `yaml:"timeout_seconds" json:"timeout_seconds"`
	EstimateRates   map[string]CareerAnswerRate `yaml:"estimate_rates" json:"estimate_rates"`
}

type CareerAnswerRate struct {
	Currency                   string `yaml:"currency" json:"currency"`
	PromptMicrosPerMillion     *int64 `yaml:"prompt_micros_per_million" json:"prompt_micros_per_million"`
	CompletionMicrosPerMillion *int64 `yaml:"completion_micros_per_million" json:"completion_micros_per_million"`
}

func (c *CareerAnswerConfig) PrivateAnswer() (bool, []string, int) {
	if c == nil {
		return (*CareerRoadmapGenerationConfig)(nil).PrivateRoadmapGeneration()
	}
	shared := CareerRoadmapGenerationConfig{Enabled: c.Enabled, AllowedModelIDs: c.AllowedModelIDs, TimeoutSeconds: c.TimeoutSeconds}
	return shared.PrivateRoadmapGeneration()
}
