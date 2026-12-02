package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// careerMembershipSnapshot is an admission snapshot, not a general purpose
// authorization grant. Workers additionally bind it to an immutable owned run.
type careerMembershipSnapshot struct {
	MembershipID        uint64
	MembershipUpdatedAt time.Time
	UserUpdatedAt       time.Time
}

// careerActiveMembership admits only an existing active web user with an exact
// active membership in an active tenant. It deliberately does not inherit native
// RBAC-disabled/admin/home-tenant fallbacks and never creates a membership.
// scope must come from CareerScopeFromContext or an already scoped persisted run,
// never request ownership fields. For worker transactions lock=true holds the
// membership/user/tenant rows through completion; an unlocked call is admission
// at query time, not a guarantee that an in-flight operation survives revocation.
func careerActiveMembership(db *gorm.DB, scope types.CareerScope, lock bool) (*careerMembershipSnapshot, error) {
	if scope.TenantID == 0 || !strings.HasPrefix(scope.SubjectID, "web_user:") || len(scope.SubjectID) <= len("web_user:") {
		return nil, types.ErrCareerForbidden
	}
	if db == nil {
		return nil, errors.New("career access storage unavailable")
	}
	query := `SELECT m.id AS membership_id,m.updated_at AS membership_updated_at,u.updated_at AS user_updated_at
 FROM users u JOIN tenant_members m ON m.user_id=u.id JOIN tenants t ON t.id=m.tenant_id
 WHERE u.id=? AND u.is_active=true AND u.deleted_at IS NULL
 AND m.tenant_id=? AND m.status='active' AND m.deleted_at IS NULL
 AND t.status='active' AND t.deleted_at IS NULL`
	if lock && db.Dialector.Name() == "postgres" {
		query += " FOR SHARE OF u,m,t"
	}
	var snapshot careerMembershipSnapshot
	result := db.Session(&gorm.Session{Logger: logger.Discard}).Raw(query, strings.TrimPrefix(scope.SubjectID, "web_user:"), scope.TenantID).Scan(&snapshot)
	if result.Error != nil {
		return nil, errors.New("career access storage unavailable")
	}
	if result.RowsAffected != 1 || snapshot.MembershipID == 0 || snapshot.MembershipUpdatedAt.IsZero() || snapshot.UserUpdatedAt.IsZero() {
		return nil, types.ErrCareerForbidden
	}
	snapshot.MembershipUpdatedAt = snapshot.MembershipUpdatedAt.UTC().Truncate(time.Microsecond)
	snapshot.UserUpdatedAt = snapshot.UserUpdatedAt.UTC().Truncate(time.Microsecond)
	return &snapshot, nil
}
