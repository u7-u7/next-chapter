package config

// Embedding has an independent deployment opt-in. Reuse the strict, copied
// private-model allowlist and 1–30 second bounds, not tenant model discovery.
type CareerEmbeddingConfig CareerRoadmapGenerationConfig

func (c *CareerEmbeddingConfig) PrivateEmbedding() (bool, []string, int) {
	return (*CareerRoadmapGenerationConfig)(c).PrivateRoadmapGeneration()
}
