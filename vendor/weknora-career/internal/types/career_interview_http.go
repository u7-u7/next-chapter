package types

// Public writes deliberately exclude trusted pins, hashes, owner, message role,
// question content and generation state.
type CareerInterviewCreateWrite struct {
	Mode              string `json:"mode"`
	ResumeStructureID string `json:"resume_structure_id"`
	ResumeRevision    int    `json:"resume_revision"`
	JobStructureID    string `json:"job_structure_id"`
	JobRevision       int    `json:"job_revision"`
	IdempotencyKey    string `json:"idempotency_key"`
}
type CareerInterviewAnswerWrite struct {
	ExpectedRevision int64  `json:"expected_revision"`
	QuestionID       string `json:"question_id"`
	QuestionSequence int    `json:"question_sequence"`
	Text             string `json:"text"`
	Skipped          bool   `json:"skipped"`
	IdempotencyKey   string `json:"idempotency_key"`
}
