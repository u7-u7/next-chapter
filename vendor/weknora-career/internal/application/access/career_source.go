package access

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// RequireCareerSourceOwner checks an already loaded Career source, immutable
// version, blob or parse-output row against the authenticated personal scope.
// The owner arguments MUST come from persisted server records, never a request
// field. Callers must also scope their database query by tenant and subject so
// that this check is defense in depth, not permission to fetch arbitrary data.
//
// This is deliberately independent from KB grants, organization shares, tenant
// role, cross-tenant superuser flags and task execution grants. None of them
// authorize another person's Career records. It does not make native KBs,
// native storage handles, search indexes or background workers private: D2
// sources remain in dedicated private staging until those paths have a full
// personal-source ACL and end-to-end verification.
func RequireCareerSourceOwner(ctx context.Context, persistedTenant uint64, persistedSubject string) error {
	scope, err := types.CareerScopeFromContext(ctx)
	if err != nil {
		return err
	}
	if persistedTenant == 0 || persistedSubject == "" ||
		persistedTenant != scope.TenantID || persistedSubject != scope.SubjectID {
		// Do not distinguish another subject's existing row from an absent row.
		return types.ErrCareerNotFound
	}
	return nil
}
