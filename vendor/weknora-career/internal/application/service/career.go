package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

type careerService struct{ repo interfaces.CareerRepository }

func NewCareerService(repo interfaces.CareerRepository) interfaces.CareerService {
	return &careerService{repo: repo}
}

func (s *careerService) Capabilities(ctx context.Context) (*types.CareerCapabilities, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	result := &types.CareerCapabilities{APIVersion: "v0.6", Stage: "prototype", NativeContext: true, OpenVikingContext: false,
		Modules: make([]types.CareerModuleCapability, 0, 15)}
	for _, id := range []string{"dashboard", "profile", "resumes", "resume-analysis", "resume-editor", "jobs", "match", "interview", "roadmap", "progress", "applications", "knowledge", "memory", "evaluation", "settings"} {
		module := types.CareerModuleCapability{ID: id, Route: "/career/" + id, Status: "planned", Reason: "Workflow implementation and acceptance verification are planned."}
		if id == "knowledge" {
			module.Status = "foundation"
			module.Reason = "Private original keyword search and durable index maintenance are opt-in; full knowledge, vector/hybrid, Agent and acceptance remain open."
		}
		if id == "profile" || id == "dashboard" {
			module.Status = "foundation"
			module.Reason = "Private profile, goals and owner-scoped PostgreSQL workflow counts are persistence foundations; complete workflow acceptance remains open."
		}
		if id == "resumes" || id == "jobs" {
			module.Status = "foundation"
			module.Reason = "Private immutable sources and evidence-bound literal review are implemented; parsing and private original keyword indexing are separately opt-in, and vector/hybrid and full RAG remain open."
		}
		if id == "resume-analysis" {
			module.Status = "foundation"
			module.Reason = "Configured native text extraction, source locations and local-rule human review are available foundations, not validated AI diagnosis or qualification verification."
		}
		if id == "match" {
			module.Status = "foundation"
			module.Reason = "Pinned confirmed-source reviews and transparent weighted evidence coverage are implemented; human judgments are not verified qualifications or AI semantic matching."
		}
		if id == "resume-editor" {
			module.Status = "foundation"
			module.Reason = "Private pinned complete-block review, immutable approvals and approved-content DOCX export are implemented; live model generation stays disabled by default. This is not verified prose rewriting, full-resume/PDF export or browser acceptance."
		}
		if id == "applications" {
			module.Status = "foundation"
			module.Reason = "Private manual applications and interview/offer/todo records use persistent owner-scoped storage and CAS. Statuses are self-reported; no external submission, calendar synchronization or browser acceptance is claimed."
		}
		if id == "roadmap" || id == "progress" {
			module.Status = "foundation"
			module.Reason = "Private manual_confirmed 30-day task DAG plans and self-reported checkins support editing and revision history. Optional native model proposals require exact disclosure and explicit consent, never auto-save, and preserve recorded progress. Resources remain unverified; skill mastery, real-provider quality and browser acceptance are not claimed."
		}
		if id == "memory" {
			module.Status = "foundation"
			module.Reason = "Private memory has explicit revision confirmation, edits returning to pending, pinned-source provenance and database deletion evidence. Confirmed selections can enter interview context only through final disclosure and consent. Confirmation is not verified fact or skill mastery; native Recall, indexing, OpenViking and browser acceptance remain open."
		}
		if id == "interview" {
			module.Status = "foundation"
			module.Reason = "Private simulated interviews support source-pinned history, explicit generation consent and evidence-bound subjective review. Separate runtime capabilities govern availability; real provider quality, Redis and browser acceptance remain open."
		}
		if id == "settings" {
			module.Status = "foundation"
			module.Reason = "Owner-scoped persisted preferences and UTC model-request budgets are available. Read-only deployment panels remain separate. Personal model keys have separate encrypted owner-scoped input; no secrets are returned. Retention erasure, embedding credentials and monetary accounting remain open."
		}
		if id == "evaluation" {
			module.Status = "foundation"
			module.Reason = "Private versioned datasets and manual_observation imports provide deterministic annotated-catalog metrics with explicit coverage and nulls. Provider labels and reported latency are unverified; human citation support is not semantic accuracy. Live Native/OpenViking execution, AI answer-quality evaluation and browser acceptance remain unavailable."
		}
		result.Modules = append(result.Modules, module)
	}
	return result, nil
}
func (s *careerService) GetProfile(ctx context.Context) (*types.CareerProfile, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	return s.repo.GetProfile(ctx)
}
func (s *careerService) PutProfile(ctx context.Context, input types.CareerProfileWrite) (*types.CareerProfile, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	if input.ExpectedRevision == nil || *input.ExpectedRevision < 0 {
		return nil, careerValidation("expected_revision", "must be a non-negative integer")
	}
	fields := input.CareerProfileFields
	for _, rule := range []struct {
		name  string
		value *string
		max   int
	}{
		{"display_name", &fields.DisplayName, 80}, {"education_level", &fields.EducationLevel, 40},
		{"city", &fields.City, 80}, {"experience_summary", &fields.ExperienceSummary, 4000},
	} {
		if err := careerText(rule.name, rule.value, rule.max, false); err != nil {
			return nil, err
		}
	}
	if fields.GraduationYear != nil && (*fields.GraduationYear < 1950 || *fields.GraduationYear > 2100) {
		return nil, careerValidation("graduation_year", "must be between 1950 and 2100")
	}
	var err error
	if fields.Skills, err = careerList("skills", fields.Skills, 50); err != nil {
		return nil, err
	}
	if fields.PreferredLocations, err = careerList("preferred_locations", fields.PreferredLocations, 20); err != nil {
		return nil, err
	}
	return s.repo.PutProfile(ctx, fields, *input.ExpectedRevision)
}
func (s *careerService) ListGoals(ctx context.Context, limit, offset int) ([]*types.CareerGoal, int64, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, 0, err
	}
	if limit < 1 || limit > 100 {
		return nil, 0, careerValidation("limit", "must be between 1 and 100")
	}
	if offset < 0 || offset > 10000 {
		return nil, 0, careerValidation("offset", "must be between 0 and 10000")
	}
	return s.repo.ListGoals(ctx, limit, offset)
}
func (s *careerService) CreateGoal(ctx context.Context, fields types.CareerGoalFields) (*types.CareerGoal, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	if err := careerValidateGoal(&fields); err != nil {
		return nil, err
	}
	return s.repo.CreateGoal(ctx, fields)
}
func (s *careerService) UpdateGoal(ctx context.Context, id string, input types.CareerGoalUpdate) (*types.CareerGoal, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	parsedID, err := uuid.Parse(id)
	if err != nil {
		return nil, types.ErrCareerNotFound
	}
	id = parsedID.String()
	if input.ExpectedRevision == nil || *input.ExpectedRevision < 1 {
		return nil, careerValidation("expected_revision", "must be a positive integer")
	}
	if err := careerValidateGoal(&input.CareerGoalFields); err != nil {
		return nil, err
	}
	return s.repo.UpdateGoal(ctx, id, input.CareerGoalFields, *input.ExpectedRevision)
}
func (s *careerService) DeleteGoal(ctx context.Context, id string, expected int64) error {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return err
	}
	parsedID, err := uuid.Parse(id)
	if err != nil {
		return types.ErrCareerNotFound
	}
	id = parsedID.String()
	if expected < 1 {
		return careerValidation("expected_revision", "must be a positive integer")
	}
	return s.repo.DeleteGoal(ctx, id, expected)
}
func (s *careerService) Dashboard(ctx context.Context) (*types.CareerDashboard, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	return s.repo.Dashboard(ctx)
}

func careerValidation(field, message string) error {
	return apperrors.NewValidationError("Invalid career input").WithDetails(map[string]string{field: message})
}
func careerText(field string, value *string, max int, required bool) error {
	if !utf8.ValidString(*value) {
		return careerValidation(field, "must contain valid UTF-8")
	}
	*value = strings.TrimSpace(*value)
	if required && *value == "" {
		return careerValidation(field, "is required")
	}
	if utf8.RuneCountInString(*value) > max {
		return careerValidation(field, "exceeds the character limit")
	}
	// PostgreSQL text cannot contain NUL. Reject explicitly rather than presenting a DB failure.
	if strings.ContainsRune(*value, '\x00') {
		return careerValidation(field, "contains an invalid character")
	}
	return nil
}
func careerList(field string, values []string, max int) ([]string, error) {
	if len(values) > max {
		return nil, careerValidation(field, "contains too many entries")
	}
	result := make([]string, len(values))
	for i, value := range values {
		result[i] = value
		if err := careerText(field, &result[i], 80, false); err != nil {
			return nil, err
		}
	}
	return result, nil
}
func careerValidateGoal(fields *types.CareerGoalFields) error {
	if err := careerText("title", &fields.Title, 120, true); err != nil {
		return err
	}
	if err := careerText("target_role", &fields.TargetRole, 120, true); err != nil {
		return err
	}
	if err := careerText("notes", &fields.Notes, 4000, false); err != nil {
		return err
	}
	fields.Priority = strings.TrimSpace(fields.Priority)
	fields.Status = strings.TrimSpace(fields.Status)
	switch fields.Priority {
	case "high", "medium", "low":
	default:
		return careerValidation("priority", "must be high, medium or low")
	}
	switch fields.Status {
	case "active", "paused", "completed":
	default:
		return careerValidation("status", "must be active, paused or completed")
	}
	if fields.TargetDate != nil {
		date := strings.TrimSpace(*fields.TargetDate)
		if len(date) != 10 {
			return careerValidation("target_date", "must be a valid YYYY-MM-DD date or null")
		}
		parsed, err := time.Parse(time.DateOnly, date)
		if err != nil || parsed.Year() < 1 {
			return careerValidation("target_date", "must be a valid YYYY-MM-DD date or null")
		}
		fields.TargetDate = &date
	}
	return nil
}
