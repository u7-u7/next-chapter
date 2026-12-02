package types

// The queue only carries a canonical run UUID. Dataset, questions, source and
// owner identities must be recovered under the private persisted-run boundary.
const TypeCareerEvaluationRun = "career:private_evaluation_run"
