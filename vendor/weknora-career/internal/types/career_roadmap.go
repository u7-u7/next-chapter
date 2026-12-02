package types

import (
	"errors"
	"time"
)

const (
	CareerRoadmapOrigin            = "manual_confirmed"
	CareerRoadmapScheduleAlgorithm = "task-dag-earliest-uuid-v1"
	CareerRoadmapWindowDays        = 30
	CareerRoadmapMaxPlans          = 20
	CareerRoadmapMaxTasks          = 100
	CareerRoadmapMaxDependencies   = 10
	CareerRoadmapMaxEdges          = 500
	CareerRoadmapMaxSkills         = 30
	CareerRoadmapMaxTaskSkills     = 30
	CareerRoadmapMaxResources      = 5
	CareerRoadmapMaxSourceRefs     = 5
	CareerRoadmapMaxCheckins       = 200
	CareerRoadmapMaxRevocations    = 200
	CareerRoadmapMaxRevisions      = 1000
	CareerRoadmapMaxTitleRunes     = 200
	CareerRoadmapMaxTextRunes      = 2000
	CareerRoadmapMaxURLBytes       = 2048
	CareerRoadmapMaxMinutes        = 720
	CareerRoadmapMaxRequestBytes   = 256 * 1024
	CareerRoadmapMaxSnapshotBytes  = 1024 * 1024
	CareerRoadmapMaxOwnerBytes     = 100 * 1024 * 1024
)

var (
	ErrCareerRoadmapInvalid = errors.New("invalid private learning plan")
	ErrCareerRoadmapLimit   = errors.New("private learning plan capacity exceeded")
)

// Safe domain diagnostics contain only enum reasons and already-submitted task IDs.
type CareerRoadmapValidationError struct {
	Reason  string
	TaskIDs []string
}

func (e *CareerRoadmapValidationError) Error() string { return "invalid private learning plan" }
func (e *CareerRoadmapValidationError) Unwrap() error { return ErrCareerRoadmapInvalid }

type CareerRoadmapGoal struct {
	Title         string   `json:"title"`
	TargetRole    string   `json:"target_role"`
	Skills        []string `json:"skills"`
	UserConfirmed bool     `json:"user_confirmed"`
}
type CareerRoadmapResource struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Tagged union; domain/HTTP reject fields not allowed for the chosen kind.
// Source text/evidence/owner are rebuilt server-side, never accepted in this DTO.
type CareerRoadmapSourceRef struct {
	Kind          string `json:"kind"`
	ReportID      string `json:"report_id,omitempty"`
	Revision      int    `json:"revision,omitempty"`
	RequirementID string `json:"requirement_id,omitempty"`
	RunID         string `json:"run_id,omitempty"`
	DimensionID   string `json:"dimension_id,omitempty"`
}
type CareerRoadmapTask struct {
	ID              string                   `json:"id"`
	Title           string                   `json:"title"`
	Description     string                   `json:"description"`
	SkillKeys       []string                 `json:"skill_keys"`
	EstimateMinutes int                      `json:"estimate_minutes"`
	ScheduledDate   string                   `json:"scheduled_date"`
	DependencyIDs   []string                 `json:"dependency_ids"`
	Resources       []CareerRoadmapResource  `json:"resources"`
	SourceRefs      []CareerRoadmapSourceRef `json:"source_refs"`
}

// GenerationSeed records the user's selected learning context before tasks exist.
// It stays immutable after creation so a later proposal cannot replace its scope.
type CareerRoadmapGenerationSeed struct {
	SourceRefs []CareerRoadmapSourceRef `json:"source_refs"`
	Resources  []CareerRoadmapResource  `json:"resources"`
}
type CareerRoadmapPlanContent struct {
	ConfirmedGoal        CareerRoadmapGoal            `json:"confirmed_goal"`
	Timezone             string                       `json:"timezone"`
	WindowStart          string                       `json:"window_start"`
	DailyCapacityMinutes int                          `json:"daily_capacity_minutes"`
	Tasks                []CareerRoadmapTask          `json:"tasks"`
	GenerationSeed       *CareerRoadmapGenerationSeed `json:"generation_seed,omitempty"`
}
type CareerRoadmapCheckin struct {
	ID           string    `json:"id"`
	TaskID       string    `json:"task_id"`
	Kind         string    `json:"kind"`
	Note         string    `json:"note"`
	ReportedDate string    `json:"reported_date"`
	CreatedAt    time.Time `json:"created_at"`
}
type CareerRoadmapRevocation struct {
	ID        string    `json:"id"`
	CheckinID string    `json:"checkin_id"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}
type CareerRoadmapTaskProgress struct {
	TaskID             string     `json:"task_id"`
	Status             string     `json:"status"`
	CompletedCheckinID *string    `json:"completed_checkin_id"`
	CompletedAt        *time.Time `json:"completed_at"`
}

// Immutable persisted aggregate. SourceState is deliberately NOT historical data.
type CareerRoadmapSnapshot struct {
	ID                   string `json:"id"`
	Revision             int64  `json:"revision"`
	Origin               string `json:"origin"`
	WindowDays           int    `json:"window_days"`
	ResourceVerification string `json:"resource_verification"`
	OriginalWindowStart  string `json:"original_window_start"`
	CareerRoadmapPlanContent
	TaskProgress []CareerRoadmapTaskProgress `json:"task_progress"`
	Checkins     []CareerRoadmapCheckin      `json:"checkins"`
	Revocations  []CareerRoadmapRevocation   `json:"revocations"`
	CreatedAt    time.Time                   `json:"created_at"`
	UpdatedAt    time.Time                   `json:"updated_at"`
}
type CareerRoadmapSourceState struct {
	Changed                bool `json:"changed"`
	MatchChanged           bool `json:"match_changed"`
	InterviewSourceChanged bool `json:"interview_source_changed"`
}
type CareerRoadmapView struct {
	CareerRoadmapSnapshot
	SourceState CareerRoadmapSourceState `json:"source_state"`
}
type CareerRoadmapSummary struct {
	ID                 string    `json:"id"`
	Revision           int64     `json:"revision"`
	Title              string    `json:"title"`
	Timezone           string    `json:"timezone"`
	WindowStart        string    `json:"window_start"`
	TaskCount          int       `json:"task_count"`
	CompletedTaskCount int       `json:"completed_task_count"`
	UpdatedAt          time.Time `json:"updated_at"`
}
type CareerRoadmapRevisionSummary struct {
	Revision  int64     `json:"revision"`
	Operation string    `json:"operation"`
	CreatedAt time.Time `json:"created_at"`
}
type CareerRoadmapCreateWrite struct {
	CareerRoadmapPlanContent
	ExplicitConfirm bool   `json:"explicit_confirm"`
	IdempotencyKey  string `json:"idempotency_key"`
}
type CareerRoadmapEditWrite struct {
	CareerRoadmapPlanContent
	ExpectedRevision int64  `json:"expected_revision"`
	ExplicitConfirm  bool   `json:"explicit_confirm"`
	IdempotencyKey   string `json:"idempotency_key"`
}
type CareerRoadmapPreviewWrite struct {
	ExpectedRevision     int64  `json:"expected_revision"`
	WindowStart          string `json:"window_start"`
	DailyCapacityMinutes int    `json:"daily_capacity_minutes"`
}
type CareerRoadmapAssignment struct {
	TaskID        string `json:"task_id"`
	ScheduledDate string `json:"scheduled_date"`
}
type CareerRoadmapPreview struct {
	AlgorithmVersion     string                    `json:"algorithm_version"`
	BaseRevision         int64                     `json:"base_revision"`
	WindowStart          string                    `json:"window_start"`
	DailyCapacityMinutes int                       `json:"daily_capacity_minutes"`
	Assignments          []CareerRoadmapAssignment `json:"assignments"`
	Digest               string                    `json:"digest"`
}
type CareerRoadmapRescheduleWrite struct {
	CareerRoadmapPreviewWrite
	AlgorithmVersion string                    `json:"algorithm_version"`
	Assignments      []CareerRoadmapAssignment `json:"assignments"`
	Digest           string                    `json:"digest"`
	ExplicitConfirm  bool                      `json:"explicit_confirm"`
	IdempotencyKey   string                    `json:"idempotency_key"`
}
type CareerRoadmapCheckinWrite struct {
	ExpectedRevision int64  `json:"expected_revision"`
	TaskID           string `json:"task_id"`
	Kind             string `json:"kind"`
	Note             string `json:"note"`
	ReportedDate     string `json:"reported_date"`
	IdempotencyKey   string `json:"idempotency_key"`
}
type CareerRoadmapRevokeWrite struct {
	ExpectedRevision int64  `json:"expected_revision"`
	Reason           string `json:"reason"`
	IdempotencyKey   string `json:"idempotency_key"`
}
type CareerRoadmapDeleteWrite struct {
	ExpectedRevision int64  `json:"expected_revision"`
	IdempotencyKey   string `json:"idempotency_key"`
}

// Trusted repository commands. RequestKey is a hash; public raw keys/owner fields
// must not be bound here. IDs and authorization are checked again in repository.
type CareerRoadmapCreate struct {
	Content    CareerRoadmapPlanContent
	RequestKey string
	Now        time.Time
}
type CareerRoadmapEdit struct {
	Content          CareerRoadmapPlanContent
	ExpectedRevision int64
	RequestKey       string
	Now              time.Time
}
type CareerRoadmapReschedule struct {
	PreviewInput     CareerRoadmapPreviewWrite
	AlgorithmVersion string
	Assignments      []CareerRoadmapAssignment
	Digest           string
	RequestKey       string
	Now              time.Time
}
type CareerRoadmapCheckinCreate struct {
	ExpectedRevision                             int64
	TaskID, Kind, Note, ReportedDate, RequestKey string
	Now                                          time.Time
}
type CareerRoadmapCheckinRevoke struct {
	ExpectedRevision   int64
	Reason, RequestKey string
	Now                time.Time
}
type CareerRoadmapDelete struct {
	ExpectedRevision int64
	RequestKey       string
	Now              time.Time
}
