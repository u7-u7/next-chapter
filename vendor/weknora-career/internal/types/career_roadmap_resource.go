package types

import (
	"errors"
	"time"
)

var (
	ErrCareerResourceCheckUnavailable = errors.New("private resource checking unavailable")
	ErrCareerResourceCheckBusy        = errors.New("private resource checking busy")
)

// A selection points into an owned current snapshot. URLs are never accepted as
// caller authority by the HTTP endpoint, and no résumé/JD text is transmitted.
type CareerRoadmapResourceSelection struct {
	Kind          string `json:"kind"`
	TaskID        string `json:"task_id,omitempty"`
	ResourceIndex int    `json:"resource_index"`
}
type CareerRoadmapResourceCheckWrite struct {
	ExpectedRevision int64                          `json:"expected_revision"`
	Selection        CareerRoadmapResourceSelection `json:"selection"`
	ExplicitConfirm  bool                           `json:"explicit_confirm"`
}
type CareerRoadmapResourceCapabilities struct {
	RoadmapID      string `json:"roadmap_id"`
	Revision       int64  `json:"revision"`
	Available      bool   `json:"available"`
	Reason         string `json:"reason"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	MaxRedirects   int    `json:"max_redirects"`
	Scope          string `json:"scope"`
}

// Probe contains bounded transport facts only. Never include a response body,
// remote headers, raw errors, cookies, credentials or a quality assertion.
type CareerRoadmapResourceProbe struct {
	Status        string `json:"status"`
	Method        string `json:"method"`
	HTTPStatus    int    `json:"http_status,omitempty"`
	RedirectCount int    `json:"redirect_count"`
	FinalOrigin   string `json:"final_origin,omitempty"`
}
type CareerRoadmapResourceCheck struct {
	RoadmapID string                         `json:"roadmap_id"`
	Revision  int64                          `json:"revision"`
	Selection CareerRoadmapResourceSelection `json:"selection"`
	Resource  CareerRoadmapResource          `json:"resource"`
	CareerRoadmapResourceProbe
	CheckedAt time.Time `json:"checked_at"`
	Scope     string    `json:"scope"`
}
