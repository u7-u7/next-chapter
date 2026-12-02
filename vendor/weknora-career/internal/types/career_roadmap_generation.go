package types

import (
	"github.com/google/uuid"
	"time"
)

// Evidence is server-resolved selected source text; it is untrusted data, never instructions.
type CareerRoadmapGenerationEvidence struct {
	Ref  CareerRoadmapSourceRef `json:"ref"`
	Text string                 `json:"text"`
}
type CareerRoadmapGenerationInput struct {
	Snapshot          CareerRoadmapSnapshot             `json:"snapshot"`
	Evidence          []CareerRoadmapGenerationEvidence `json:"evidence"`
	AdjustmentTaskIDs []string                          `json:"adjustment_task_ids,omitempty"`
}
type CareerRoadmapGenerationMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type CareerRoadmapGenerationIntentWrite struct {
	ExpectedRevision  int64    `json:"expected_revision"`
	ModelID           string   `json:"model_id"`
	AdjustmentTaskIDs []string `json:"adjustment_task_ids,omitempty"`
}
type CareerRoadmapGenerationConfirmWrite struct {
	ApproveConfirmed bool   `json:"approve_confirmed"`
	IdempotencyKey   string `json:"idempotency_key"`
}
type CareerRoadmapGenerationCapabilities struct {
	Available bool                         `json:"available"`
	Reason    string                       `json:"reason"`
	Models    []CareerInterviewModelChoice `json:"models"`
}
type CareerRoadmapGenerationIntent struct {
	ID                string                           `json:"id"`
	RoadmapID         string                           `json:"roadmap_id"`
	BaseRevision      int64                            `json:"base_revision"`
	ModelID           string                           `json:"model_id"`
	Provider          string                           `json:"provider"`
	ModelName         string                           `json:"model_name"`
	Destination       string                           `json:"destination"`
	Messages          []CareerRoadmapGenerationMessage `json:"messages"`
	ExpiresAt         time.Time                        `json:"expires_at"`
	Consumed          bool                             `json:"consumed"`
	RunID             *string                          `json:"run_id"`
	DeliveryWarning   bool                             `json:"delivery_warning"`
	AdjustmentTaskIDs []string                         `json:"adjustment_task_ids,omitempty"`
}
type CareerRoadmapGenerationRun struct {
	ID                string     `json:"id"`
	IntentID          string     `json:"intent_id"`
	RoadmapID         string     `json:"roadmap_id"`
	BaseRevision      int64      `json:"base_revision"`
	Status            string     `json:"status"`
	SafeCode          string     `json:"safe_code"`
	DeliveryUnknown   bool       `json:"delivery_unknown"`
	DeadlineAt        *time.Time `json:"deadline_at"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	AdjustmentTaskIDs []string   `json:"adjustment_task_ids,omitempty"`
}
type CareerRoadmapGenerationOutput struct {
	RunID             string                   `json:"run_id"`
	RoadmapID         string                   `json:"roadmap_id"`
	BaseRevision      int64                    `json:"base_revision"`
	Proposal          CareerRoadmapPlanContent `json:"proposal"`
	AdjustmentTaskIDs []string                 `json:"adjustment_task_ids,omitempty"`
}

// Nil preserves the legacy full-plan protocol. An explicit selection must be
// nonempty and canonical before any model selection or persistence is attempted.
func CareerRoadmapAdjustmentIDsValid(ids []string) bool {
	if ids == nil {
		return true
	}
	if len(ids) == 0 || len(ids) > CareerRoadmapMaxTasks {
		return false
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		value, err := uuid.Parse(id)
		if err != nil || value == uuid.Nil || value.String() != id || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}
