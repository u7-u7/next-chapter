package config

// Research transmission has its own deployment opt-in. Enabling direct answers
// or query embedding must never enable this multi-turn execution service.
type CareerAgentConfig CareerRoadmapGenerationConfig

func (c *CareerAgentConfig) PrivateAgent() (bool, []string, int) {
	return (*CareerRoadmapGenerationConfig)(c).PrivateRoadmapGeneration()
}
