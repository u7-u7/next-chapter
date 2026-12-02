package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type careerRepository struct{ db *gorm.DB }

func NewCareerRepository(db *gorm.DB) interfaces.CareerRepository { return &careerRepository{db: db} }

// scoped resolves ownership anew even when invoked without the HTTP/service layer.
func (r *careerRepository) scoped(ctx context.Context) (*gorm.DB, types.CareerScope, error) {
	scope, err := types.CareerScopeFromContext(ctx)
	if err != nil {
		return nil, scope, err
	}
	if r.db == nil {
		return nil, scope, errors.New("career database unavailable")
	}
	db := r.db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx)
	if _, err := careerActiveMembership(db, scope, false); err != nil {
		return nil, scope, err
	}
	// Career fields can contain personal text; inherited SQL error logging may interpolate it.
	// Return errors for safe HTTP mapping without emitting raw statements or parameters.
	return db.Where("tenant_id = ? AND subject_id = ?", scope.TenantID, scope.SubjectID), scope, nil
}

func (r *careerRepository) GetProfile(ctx context.Context) (*types.CareerProfile, error) {
	db, _, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var result types.CareerProfile
	err = db.Take(&result).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	careerProfileUTC(&result)
	return &result, nil
}

func (r *careerRepository) PutProfile(ctx context.Context, fields types.CareerProfileFields, expected int64) (*types.CareerProfile, error) {
	db, scope, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	if expected < 0 {
		return nil, types.ErrCareerConflict
	}
	if fields.Skills == nil {
		fields.Skills = []string{}
	}
	if fields.PreferredLocations == nil {
		fields.PreferredLocations = []string{}
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	if expected == 0 {
		result := types.CareerProfile{ID: uuid.NewString(), TenantID: scope.TenantID, SubjectID: scope.SubjectID,
			CareerProfileFields: fields, Revision: 1, CreatedAt: now, UpdatedAt: now}
		// DO NOTHING makes concurrent first saves a conflict, never an overwrite.
		res := db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "subject_id"}}, DoNothing: true}).Create(&result)
		if res.Error != nil {
			return nil, res.Error
		}
		if res.RowsAffected == 0 {
			return nil, types.ErrCareerConflict
		}
		return &result, nil
	}
	skills, err := json.Marshal(fields.Skills)
	if err != nil {
		return nil, err
	}
	locations, err := json.Marshal(fields.PreferredLocations)
	if err != nil {
		return nil, err
	}
	var result types.CareerProfile
	res := db.Model(&result).Clauses(clause.Returning{}).Where("revision = ?", expected).Updates(map[string]any{
		"display_name": fields.DisplayName, "education_level": fields.EducationLevel, "graduation_year": fields.GraduationYear,
		"city": fields.City, "experience_summary": fields.ExperienceSummary, "skills": string(skills),
		"preferred_locations": string(locations), "revision": gorm.Expr("revision + 1"), "updated_at": now,
	})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, types.ErrCareerConflict
	}
	careerProfileUTC(&result)
	return &result, nil
}

func (r *careerRepository) ListGoals(ctx context.Context, limit, offset int) ([]*types.CareerGoal, int64, error) {
	db, _, err := r.scoped(ctx)
	if err != nil {
		return nil, 0, err
	}
	// Bound DB work even for callers bypassing service validation.
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return nil, 0, errors.New("invalid career pagination")
	}
	var total int64
	if err := db.Session(&gorm.Session{}).Model(&types.CareerGoal{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]*types.CareerGoal, 0)
	if err := db.Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	for _, row := range rows {
		careerGoalUTC(row)
	}
	return rows, total, nil
}

func (r *careerRepository) CreateGoal(ctx context.Context, fields types.CareerGoalFields) (*types.CareerGoal, error) {
	db, scope, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	result := types.CareerGoal{ID: uuid.NewString(), TenantID: scope.TenantID, SubjectID: scope.SubjectID,
		CareerGoalFields: fields, Revision: 1, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&result).Error; err != nil {
		return nil, err
	}
	return &result, nil
}

func (r *careerRepository) UpdateGoal(ctx context.Context, id string, fields types.CareerGoalFields, expected int64) (*types.CareerGoal, error) {
	db, _, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var result types.CareerGoal
	res := db.Model(&result).Clauses(clause.Returning{}).Where("id = ? AND revision = ?", id, expected).Updates(map[string]any{
		"title": fields.Title, "target_role": fields.TargetRole, "target_date": fields.TargetDate,
		"priority": fields.Priority, "status": fields.Status, "notes": fields.Notes,
		"revision": gorm.Expr("revision + 1"), "updated_at": time.Now().UTC().Truncate(time.Microsecond),
	})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, r.goalWriteMiss(ctx, id)
	}
	careerGoalUTC(&result)
	return &result, nil
}

func (r *careerRepository) DeleteGoal(ctx context.Context, id string, expected int64) error {
	db, _, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	res := db.Where("id = ? AND revision = ?", id, expected).Delete(&types.CareerGoal{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return r.goalWriteMiss(ctx, id)
	}
	return nil
}

func (r *careerRepository) goalWriteMiss(ctx context.Context, id string) error {
	db, _, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	var count int64
	if err := db.Model(&types.CareerGoal{}).Where("id = ?", id).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return types.ErrCareerNotFound
	}
	return types.ErrCareerConflict
}

func (r *careerRepository) Dashboard(ctx context.Context) (*types.CareerDashboard, error) {
	_, scope, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	// Missing migrations are unknown, never fabricated zeroes. Once a table is
	// present, a broken query is an error rather than an unavailable fallback.
	read := r.db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx)
	tables := careerDashboardTables{}
	if r.db.Dialector.Name() == "postgres" {
		if err := read.Raw(`SELECT
  to_regclass('career_documents') IS NOT NULL AS documents,
  to_regclass('career_applications') IS NOT NULL AS applications,
  to_regclass('career_interview_sessions') IS NOT NULL AS interviews,
  to_regclass('career_roadmaps') IS NOT NULL AND
  to_regclass('career_roadmap_snapshots') IS NOT NULL AS roadmaps`).Scan(&tables).Error; err != nil {
			return nil, err
		}
	}
	query, args := careerDashboardProjection(scope, tables)
	var result struct {
		types.CareerDashboard
		InvalidRoadmap bool
	}
	if err := read.Raw(query, args...).Scan(&result).Error; err != nil {
		return nil, err
	}
	if result.InvalidRoadmap {
		return nil, types.ErrCareerConflict
	}
	return &result.CareerDashboard, nil
}

// Every optional metric uses the same authenticated scope. The final statement
// reads all counts from one database snapshot; the preceding catalog lookup
// only decides which migrated tables can be referenced.
type careerDashboardTables struct {
	Documents, Applications, Interviews, Roadmaps bool
}

func careerDashboardProjection(scope types.CareerScope, tables careerDashboardTables) (string, []any) {
	args := []any{scope.TenantID, scope.SubjectID}
	prefix := ""
	resume, applications, interviews, checkins := "NULL", "NULL", "NULL", "NULL"
	invalidRoadmap := "false"
	if tables.Roadmaps {
		// Only the current immutable snapshot of a surviving roadmap contributes.
		// A source deletion cascades through the roadmap, removing all counts.
		// Guard malformed/missing snapshots explicitly instead of silently reading
		// history or coalescing unavailable data to a successful zero.
		prefix = `WITH current_roadmaps AS (
  SELECT r.id, r.current_revision, s.content,
    (s.roadmap_id IS NULL OR
     (s.content->>'id') IS DISTINCT FROM r.id::text OR
     (s.content->>'revision') IS DISTINCT FROM r.current_revision::text OR
     jsonb_typeof(s.content->'checkins') IS DISTINCT FROM 'array' OR
     jsonb_typeof(s.content->'revocations') IS DISTINCT FROM 'array') AS invalid
  FROM career_roadmaps r LEFT JOIN career_roadmap_snapshots s
    ON s.roadmap_id=r.id AND s.revision=r.current_revision
    AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
  WHERE r.tenant_id=? AND r.subject_id=?
) `
		args = []any{scope.TenantID, scope.SubjectID, scope.TenantID, scope.SubjectID}
		checkins = `(SELECT COUNT(*) FROM current_roadmaps r
  CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN NOT r.invalid THEN r.content->'checkins' ELSE '[]'::jsonb END) c
  WHERE c->>'kind' IN ('progress','complete') AND NOT EXISTS (
    SELECT 1 FROM jsonb_array_elements(CASE WHEN NOT r.invalid THEN r.content->'revocations' ELSE '[]'::jsonb END) v
    WHERE v->>'checkin_id'=c->>'id'
  ))`
		invalidRoadmap = "EXISTS (SELECT 1 FROM current_roadmaps WHERE invalid)"
	}
	if tables.Documents {
		resume = "(SELECT COUNT(*) FROM career_documents WHERE tenant_id=? AND subject_id=? AND kind='resume')"
		args = append(args, scope.TenantID, scope.SubjectID)
	}
	if tables.Applications {
		applications = "(SELECT COUNT(*) FROM career_applications WHERE tenant_id=? AND subject_id=?)"
		args = append(args, scope.TenantID, scope.SubjectID)
	}
	if tables.Interviews {
		// 'ended' denotes a completed simulated session, not passing an interview.
		interviews = "(SELECT COUNT(*) FROM career_interview_sessions WHERE tenant_id=? AND subject_id=? AND status='ended')"
		args = append(args, scope.TenantID, scope.SubjectID)
	}
	args = append(args, scope.TenantID, scope.SubjectID)
	return prefix + `SELECT
  EXISTS (SELECT 1 FROM career_profiles WHERE tenant_id=? AND subject_id=?) AS profile_exists,
  ` + resume + ` AS resume_count,
  ` + applications + ` AS application_count,
  ` + interviews + ` AS completed_interview_count,
  ` + checkins + ` AS learning_checkin_count,
  ` + invalidRoadmap + ` AS invalid_roadmap,
  COUNT(*) AS goal_count,
  COALESCE(SUM(CASE WHEN status='active' THEN 1 ELSE 0 END),0) AS active_goal_count
  FROM career_goals WHERE tenant_id=? AND subject_id=?`, args
}

func careerProfileUTC(profile *types.CareerProfile) {
	profile.CreatedAt = profile.CreatedAt.UTC()
	profile.UpdatedAt = profile.UpdatedAt.UTC()
	if profile.Skills == nil {
		profile.Skills = []string{}
	}
	if profile.PreferredLocations == nil {
		profile.PreferredLocations = []string{}
	}
}
func careerGoalUTC(goal *types.CareerGoal) {
	goal.CreatedAt = goal.CreatedAt.UTC()
	goal.UpdatedAt = goal.UpdatedAt.UTC()
}
