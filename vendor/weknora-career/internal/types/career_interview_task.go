package types

// Payload is canonical {"run_id":"UUID"} only. Private owner/source/model text
// must never enter the generic queue, observability or task inspector surface.
const TypeCareerInterviewGeneration = "career:private_interview_generation"
