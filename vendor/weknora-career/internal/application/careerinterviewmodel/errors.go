package careerinterviewmodel

// Error is safe for private job state. Provider raw errors and response bodies
// must never be logged, persisted in status or returned to public handlers.
type Error string

func (e Error) Error() string { return string(e) }

const (
	Unavailable     Error = "model_unavailable"
	Forbidden       Error = "model_transmission_not_authorized"
	InvalidInput    Error = "invalid_interview_input"
	InvalidOutput   Error = "invalid_model_output"
	Timeout         Error = "model_timeout"
	Canceled        Error = "model_canceled"
	ProviderFailure Error = "model_failed"
)
