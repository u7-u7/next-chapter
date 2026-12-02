package types

// HTTP accepts no owner, digest, source payload, protocol, parent or output fields.
type CareerInterviewIntentWrite struct {
	SelectedMemories []CareerInterviewMemorySelection `json:"selected_memories,omitempty"`
	ExpectedRevision int64                            `json:"expected_revision"`
	Operation        string                           `json:"operation"`
	ModelID          string                           `json:"model_id"`
}
type CareerInterviewIntentConfirmWrite struct {
	ApproveConfirmed bool   `json:"approve_confirmed"`
	IdempotencyKey   string `json:"idempotency_key"`
}
type CareerInterviewModelChoice struct {
	ID          string `json:"id"`
	Provider    string `json:"provider"`
	ModelName   string `json:"model_name"`
	Destination string `json:"destination"`
}
type CareerInterviewGenerationCapabilities struct {
	Available bool                         `json:"available"`
	Reason    string                       `json:"reason"`
	Models    []CareerInterviewModelChoice `json:"models"`
}
