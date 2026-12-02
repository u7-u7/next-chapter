package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type careerRecordingRepo struct {
	interfaces.CareerRepository
	calls   int
	err     error
	profile types.CareerProfileFields
	goal    types.CareerGoalFields
}

func (r *careerRecordingRepo) GetProfile(context.Context) (*types.CareerProfile, error) {
	r.calls++
	return nil, r.err
}
func (r *careerRecordingRepo) PutProfile(_ context.Context, fields types.CareerProfileFields, _ int64) (*types.CareerProfile, error) {
	r.calls++
	r.profile = fields
	return &types.CareerProfile{CareerProfileFields: fields}, r.err
}
func (r *careerRecordingRepo) ListGoals(context.Context, int, int) ([]*types.CareerGoal, int64, error) {
	r.calls++
	return []*types.CareerGoal{}, 0, r.err
}
func (r *careerRecordingRepo) CreateGoal(_ context.Context, fields types.CareerGoalFields) (*types.CareerGoal, error) {
	r.calls++
	r.goal = fields
	return &types.CareerGoal{CareerGoalFields: fields}, r.err
}
func (r *careerRecordingRepo) UpdateGoal(_ context.Context, _ string, fields types.CareerGoalFields, _ int64) (*types.CareerGoal, error) {
	r.calls++
	r.goal = fields
	return &types.CareerGoal{CareerGoalFields: fields}, r.err
}
func (r *careerRecordingRepo) DeleteGoal(context.Context, string, int64) error {
	r.calls++
	return r.err
}
func (r *careerRecordingRepo) Dashboard(context.Context) (*types.CareerDashboard, error) {
	r.calls++
	return nil, r.err
}
func careerServiceContext() context.Context {
	return types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
}
func careerRevision(v int64) *int64 { return &v }
func careerGoalInput() types.CareerGoalFields {
	return types.CareerGoalFields{Title: "  Backend engineer  ", TargetRole: " Go ", Priority: "high", Status: "active"}
}
func requireCareerValidation(t *testing.T, err error) {
	t.Helper()
	var app *apperrors.AppError
	require.ErrorAs(t, err, &app)
	require.Equal(t, apperrors.ErrValidation, app.Code)
}

func TestCareerServiceProfileValidation(t *testing.T) {
	repo := &careerRecordingRepo{}
	svc := NewCareerService(repo)
	ctx := careerServiceContext()
	input := types.CareerProfileWrite{ExpectedRevision: careerRevision(0), CareerProfileFields: types.CareerProfileFields{DisplayName: "  " + strings.Repeat("学", 80) + " ", Skills: []string{" Go "}}}
	_, err := svc.PutProfile(ctx, input)
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("学", 80), repo.profile.DisplayName)
	require.Equal(t, []string{"Go"}, repo.profile.Skills)
	require.NotNil(t, repo.profile.PreferredLocations)
	tests := []struct {
		name   string
		change func(*types.CareerProfileWrite)
	}{
		{"revision missing", func(p *types.CareerProfileWrite) { p.ExpectedRevision = nil }},
		{"revision negative", func(p *types.CareerProfileWrite) { p.ExpectedRevision = careerRevision(-1) }},
		{"unicode length", func(p *types.CareerProfileWrite) { p.DisplayName = strings.Repeat("学", 81) }},
		{"education", func(p *types.CareerProfileWrite) { p.EducationLevel = strings.Repeat("a", 41) }},
		{"city", func(p *types.CareerProfileWrite) { p.City = strings.Repeat("a", 81) }},
		{"summary", func(p *types.CareerProfileWrite) { p.ExperienceSummary = strings.Repeat("学", 4001) }},
		{"year", func(p *types.CareerProfileWrite) { year := 1949; p.GraduationYear = &year }},
		{"skills count", func(p *types.CareerProfileWrite) { p.Skills = make([]string, 51) }},
		{"skill length", func(p *types.CareerProfileWrite) { p.Skills = []string{strings.Repeat("学", 81)} }},
		{"locations count", func(p *types.CareerProfileWrite) { p.PreferredLocations = make([]string, 21) }},
		{"location length", func(p *types.CareerProfileWrite) { p.PreferredLocations = []string{strings.Repeat("学", 81)} }},
		{"nul", func(p *types.CareerProfileWrite) { p.City = "A\x00B" }},
		{"invalid utf8", func(p *types.CareerProfileWrite) { p.City = string([]byte{0xff}) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			candidate := input
			tt.change(&candidate)
			before := repo.calls
			_, err := svc.PutProfile(ctx, candidate)
			requireCareerValidation(t, err)
			require.Equal(t, before, repo.calls)
		})
	}
}

func TestCareerServiceGoalValidationAndErrors(t *testing.T) {
	repo := &careerRecordingRepo{}
	svc := NewCareerService(repo)
	ctx := careerServiceContext()
	valid := careerGoalInput()
	_, err := svc.CreateGoal(ctx, valid)
	require.NoError(t, err)
	require.Equal(t, "Backend engineer", repo.goal.Title)
	require.Equal(t, "Go", repo.goal.TargetRole)
	tests := []struct {
		name   string
		change func(*types.CareerGoalFields)
	}{
		{"title required", func(p *types.CareerGoalFields) { p.Title = "  " }},
		{"title length", func(p *types.CareerGoalFields) { p.Title = strings.Repeat("学", 121) }},
		{"role required", func(p *types.CareerGoalFields) { p.TargetRole = "" }},
		{"role length", func(p *types.CareerGoalFields) { p.TargetRole = strings.Repeat("学", 121) }},
		{"notes", func(p *types.CareerGoalFields) { p.Notes = strings.Repeat("学", 4001) }},
		{"priority", func(p *types.CareerGoalFields) { p.Priority = "urgent" }},
		{"status", func(p *types.CareerGoalFields) { p.Status = "done" }},
		{"impossible date", func(p *types.CareerGoalFields) { v := "2026-02-29"; p.TargetDate = &v }},
		{"short date", func(p *types.CareerGoalFields) { v := "2026-2-01"; p.TargetDate = &v }},
		{"empty date", func(p *types.CareerGoalFields) { v := ""; p.TargetDate = &v }},
		{"year zero", func(p *types.CareerGoalFields) { v := "0000-01-01"; p.TargetDate = &v }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := valid
			tt.change(&p)
			before := repo.calls
			_, err := svc.CreateGoal(ctx, p)
			requireCareerValidation(t, err)
			_, err = svc.UpdateGoal(ctx, uuid.NewString(), types.CareerGoalUpdate{ExpectedRevision: careerRevision(1), CareerGoalFields: p})
			requireCareerValidation(t, err)
			require.Equal(t, before, repo.calls)
		})
	}
	leap := "2028-02-29"
	valid.TargetDate = &leap
	_, err = svc.CreateGoal(ctx, valid)
	require.NoError(t, err)
	for _, revision := range []*int64{nil, careerRevision(0), careerRevision(-1)} {
		_, err = svc.UpdateGoal(ctx, uuid.NewString(), types.CareerGoalUpdate{ExpectedRevision: revision, CareerGoalFields: valid})
		requireCareerValidation(t, err)
	}
	_, err = svc.UpdateGoal(ctx, "bad-id", types.CareerGoalUpdate{ExpectedRevision: careerRevision(1), CareerGoalFields: valid})
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	require.ErrorIs(t, svc.DeleteGoal(ctx, "bad-id", 1), types.ErrCareerNotFound)
	requireCareerValidation(t, svc.DeleteGoal(ctx, uuid.NewString(), 0))
	for _, paging := range [][2]int{{0, 0}, {101, 0}, {50, -1}, {50, 10001}} {
		_, _, err = svc.ListGoals(ctx, paging[0], paging[1])
		requireCareerValidation(t, err)
	}
	repo.err = errors.New("database offline")
	_, err = svc.GetProfile(ctx)
	require.ErrorIs(t, err, repo.err)
	_, err = svc.CreateGoal(ctx, valid)
	require.ErrorIs(t, err, repo.err)
	_, err = svc.Dashboard(ctx)
	require.ErrorIs(t, err, repo.err)
}

func TestCareerServiceRejectsEveryUnscopedOrNonWebOperation(t *testing.T) {
	repo := &careerRecordingRepo{}
	svc := NewCareerService(repo)
	contexts := []context.Context{context.Background(), types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1)), types.Principal{Type: types.PrincipalIMUser, ID: "someone"})}
	for _, ctx := range contexts {
		_, err := svc.Capabilities(ctx)
		require.Error(t, err)
		_, err = svc.GetProfile(ctx)
		require.Error(t, err)
		_, err = svc.PutProfile(ctx, types.CareerProfileWrite{ExpectedRevision: careerRevision(0)})
		require.Error(t, err)
		_, _, err = svc.ListGoals(ctx, 50, 0)
		require.Error(t, err)
		_, err = svc.CreateGoal(ctx, careerGoalInput())
		require.Error(t, err)
		_, err = svc.UpdateGoal(ctx, uuid.NewString(), types.CareerGoalUpdate{ExpectedRevision: careerRevision(1), CareerGoalFields: careerGoalInput()})
		require.Error(t, err)
		require.Error(t, svc.DeleteGoal(ctx, uuid.NewString(), 1))
		_, err = svc.Dashboard(ctx)
		require.Error(t, err)
	}
	require.Zero(t, repo.calls)
	capabilities, err := svc.Capabilities(careerServiceContext())
	require.NoError(t, err)
	require.Equal(t, "v0.6", capabilities.APIVersion)
	require.Equal(t, "prototype", capabilities.Stage)
	require.Len(t, capabilities.Modules, 15)
	require.True(t, capabilities.NativeContext)
	require.False(t, capabilities.OpenVikingContext)
	seen := map[string]bool{}
	for _, module := range capabilities.Modules {
		require.False(t, seen[module.ID])
		seen[module.ID] = true
		require.Equal(t, "/career/"+module.ID, module.Route)
		if module.ID != "knowledge" {
			require.Equal(t, "foundation", module.Status)
			if module.ID == "roadmap" || module.ID == "progress" {
				require.Contains(t, module.Reason, "manual_confirmed")
				require.Contains(t, module.Reason, "self-reported")
				require.Contains(t, module.Reason, "unverified")
				require.Contains(t, module.Reason, "Optional native model proposals")
				require.Contains(t, module.Reason, "never auto-save")
			}
			if module.ID == "evaluation" {
				require.Contains(t, module.Reason, "manual_observation")
				require.Contains(t, module.Reason, "explicit coverage and nulls")
				require.Contains(t, module.Reason, "Provider labels and reported latency are unverified")
				require.Contains(t, module.Reason, "human citation support is not semantic accuracy")
				require.Contains(t, module.Reason, "Live Native/OpenViking execution, AI answer-quality evaluation and browser acceptance remain unavailable")
			}
			if module.ID == "memory" {
				require.Contains(t, module.Reason, "edits returning to pending")
				require.Contains(t, module.Reason, "not verified fact or skill mastery")
				require.Contains(t, module.Reason, "final disclosure and consent")
				require.Contains(t, module.Reason, "native Recall, indexing, OpenViking and browser acceptance remain open")
			}
			if module.ID == "settings" {
				require.Contains(t, module.Reason, "Read-only")
				require.Contains(t, module.Reason, "persisted preferences")
				require.Contains(t, module.Reason, "model-request budgets")
				require.Contains(t, module.Reason, "no secrets are returned")
			}
			if module.ID == "interview" {
				require.Contains(t, module.Reason, "explicit generation consent")
				require.Contains(t, module.Reason, "real provider quality, Redis and browser acceptance remain open")
			}
			if module.ID == "applications" {
				require.Contains(t, module.Reason, "self-reported")
				require.Contains(t, module.Reason, "no external submission")
			}
		} else {
			require.Equal(t, "foundation", module.Status)
			require.Contains(t, module.Reason, "opt-in")
			require.Contains(t, module.Reason, "vector/hybrid")
			require.Contains(t, module.Reason, "remain open")
		}
	}
}
