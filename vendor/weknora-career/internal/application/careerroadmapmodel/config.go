// Package careerroadmapmodel sends a disclosed learning-plan proposal through
// the existing native text-model transport. It neither saves plans nor grants
// consent; a durable repository must authorize and fence every transmission.
package careerroadmapmodel

import "time"

type Config struct {
	Enabled         bool
	AllowedModelIDs []string
	Timeout         time.Duration
}
type Error string

func (e Error) Error() string { return string(e) }

const (
	Unavailable     Error = "model_unavailable"
	Forbidden       Error = "model_transmission_not_authorized"
	InvalidInput    Error = "invalid_roadmap_input"
	InvalidOutput   Error = "invalid_model_output"
	Timeout         Error = "model_timeout"
	Canceled        Error = "model_canceled"
	ProviderFailure Error = "model_failed"
)
