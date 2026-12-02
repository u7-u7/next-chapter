package careerinterviewmodel

import "time"

// Config is trusted server configuration, never a public request DTO.
type Config struct {
	Enabled         bool
	AllowedModelIDs []string
	Timeout         time.Duration
}
