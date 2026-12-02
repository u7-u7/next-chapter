package types

// Scores belong to one engine and manifest; they are not comparable across
// providers. Only canonical evidence identities cross the retrieval boundary.
type CareerEvaluationRankedHit struct {
	EvidenceID string  `json:"evidence_id"`
	Score      float64 `json:"score"`
}

type CareerEvaluationNativeCase struct {
	CaseID         string                      `json:"case_id"`
	Hits           []CareerEvaluationRankedHit `json:"hits"`
	QueryElapsedMS float64                     `json:"query_elapsed_ms"`
}

type CareerEvaluationNativeBatch struct {
	EngineVersion string                       `json:"engine_version"`
	Algorithm     string                       `json:"algorithm"`
	IndexBuildMS  float64                      `json:"index_build_ms"`
	Cases         []CareerEvaluationNativeCase `json:"cases"`
}
