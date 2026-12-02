package types

import (
	"context"
	"errors"
	"time"
)

var (
	ErrCareerUnauthorized = errors.New("career requires a signed-in workspace user")
	ErrCareerForbidden    = errors.New("career currently supports web users only")
	ErrCareerNotFound     = errors.New("career resource not found")
	ErrCareerConflict     = errors.New("career resource changed; reload before saving")
)

// CareerScope is resolved exclusively from the authenticated context, never JSON.
// Tenant admins have no implicit access to another subject's personal records.
type CareerScope struct {
	TenantID  uint64
	SubjectID string
}

func CareerScopeFromContext(ctx context.Context) (CareerScope, error) {
	if ctx == nil {
		return CareerScope{}, ErrCareerUnauthorized
	}
	tenant, ok := TenantIDFromContext(ctx)
	principal, hasPrincipal := PrincipalFromContext(ctx)
	if !ok || tenant == 0 || !hasPrincipal {
		return CareerScope{}, ErrCareerUnauthorized
	}
	if principal.Type != PrincipalWebUser {
		return CareerScope{}, ErrCareerForbidden
	}
	// Personal Career records are not tenant-owned KBs. An execution-tenant
	// switch used by shared-agent/native-KB work must not move the authenticated
	// user's personal scope. CallerFromContext also supports legacy contexts
	// that have not needed an execution switch.
	caller := CallerFromContext(ctx)
	if caller.TenantID == 0 || caller.TenantID != tenant ||
		(caller.UserID != "" && caller.UserID != principal.ID) {
		return CareerScope{}, ErrCareerForbidden
	}
	// API-key grants cannot authorize personal sources, even if a caller
	// accidentally retained a web-user principal in a derived context.
	if _, machine := TenantAPIKeyScopeFromContext(ctx); machine {
		return CareerScope{}, ErrCareerForbidden
	}
	return CareerScope{TenantID: caller.TenantID, SubjectID: principal.StorageID()}, nil
}

// CareerProfileFields are self-reported, not verified resume evidence.
type CareerProfileFields struct {
	DisplayName        string   `json:"display_name"`
	EducationLevel     string   `json:"education_level"`
	GraduationYear     *int     `json:"graduation_year"`
	City               string   `json:"city"`
	ExperienceSummary  string   `json:"experience_summary"`
	Skills             []string `json:"skills" gorm:"serializer:json;type:jsonb"`
	PreferredLocations []string `json:"preferred_locations" gorm:"serializer:json;type:jsonb"`
}
type CareerProfile struct {
	ID                  string `json:"id" gorm:"type:uuid;primaryKey"`
	TenantID            uint64 `json:"-" gorm:"uniqueIndex:career_profiles_owner"`
	SubjectID           string `json:"-" gorm:"size:512;uniqueIndex:career_profiles_owner"`
	CareerProfileFields `gorm:"embedded"`
	Revision            int64     `json:"revision"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

func (CareerProfile) TableName() string { return "career_profiles" }

type CareerProfileWrite struct {
	ExpectedRevision *int64 `json:"expected_revision"`
	CareerProfileFields
}

type CareerGoalFields struct {
	Title      string  `json:"title"`
	TargetRole string  `json:"target_role"`
	TargetDate *string `json:"target_date" gorm:"type:varchar(10)"`
	Priority   string  `json:"priority"`
	Status     string  `json:"status"`
	Notes      string  `json:"notes"`
}
type CareerGoal struct {
	ID               string `json:"id" gorm:"type:uuid;primaryKey"`
	TenantID         uint64 `json:"-" gorm:"index:career_goals_owner"`
	SubjectID        string `json:"-" gorm:"size:512;index:career_goals_owner"`
	CareerGoalFields `gorm:"embedded"`
	Revision         int64     `json:"revision"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

func (CareerGoal) TableName() string { return "career_goals" }

type CareerGoalUpdate struct {
	ExpectedRevision *int64 `json:"expected_revision"`
	CareerGoalFields
}

type CareerDashboard struct {
	ProfileExists           bool   `json:"profile_exists"`
	GoalCount               int64  `json:"goal_count"`
	ActiveGoalCount         int64  `json:"active_goal_count"`
	ResumeCount             *int64 `json:"resume_count"`
	ApplicationCount        *int64 `json:"application_count"`
	CompletedInterviewCount *int64 `json:"completed_interview_count"`
	LearningCheckinCount    *int64 `json:"learning_checkin_count"`
}
type CareerModuleCapability struct {
	ID     string `json:"id"`
	Route  string `json:"route"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}
type CareerCapabilities struct {
	APIVersion        string                   `json:"api_version"`
	Stage             string                   `json:"stage"`
	NativeContext     bool                     `json:"native_context"`
	OpenVikingContext bool                     `json:"openviking_context"`
	Modules           []CareerModuleCapability `json:"modules"`
}
