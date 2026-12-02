package config

// Diagnosis has its own default-off deployment gate and native model allowlist.
// Reuse validation only; enabling composition/rewrite never enables diagnosis.
type CareerDiagnosisConfig = CareerGenerationConfig
