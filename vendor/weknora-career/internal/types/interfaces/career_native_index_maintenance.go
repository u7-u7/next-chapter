package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

// Trusted server maintenance only: no HTTP/user-selected owner or table input.
// Destructive privacy cleanup must survive inactive/deleted principals.
type CareerNativeIndexMaintenanceRepository interface {
	ClaimCleanup(context.Context) (*types.CareerNativeIndexCleanupLease, error)
	CompleteCleanup(context.Context, types.CareerNativeIndexCleanupLease) (bool, error)
	RebuildNext(context.Context) (bool, error)
}
