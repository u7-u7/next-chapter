package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

type CareerNativePrivateRepository interface {
	CreatePolicy(context.Context, types.CareerNativePolicyCreate) (*types.CareerNativePolicy, error)
	GetPolicy(context.Context, string) (*types.CareerNativePolicy, error)
	ListPolicies(context.Context, int, int) ([]types.CareerNativePolicy, int64, error)
	TombstonePolicy(context.Context, string, int64) (*types.CareerNativePolicy, error)
	// Internal adapter transaction boundary, not HTTP DTO/capability construction.
	// Callback must not retain text/transaction, enqueue external work or call models.
	WithAuthorizedSources(context.Context, []types.CareerNativeSourceSelection, func(*gorm.DB, []types.CareerNativeAuthorizedSource) error) error
	// Original owner may inspect pending-only metadata. Verified outcomes live in
	// migration 158's internal receipts; this interface adds no success HTTP API.
	PendingPurges(context.Context, int) ([]types.CareerNativePurgeIntent, error)
}
