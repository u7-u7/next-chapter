package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

type CareerMemoryProjectionRepository interface {
	Get(context.Context, string) (*types.CareerMemoryProjection, error)
	List(context.Context, string, int, int) ([]types.CareerMemoryProjection, int64, error)
	Prepare(context.Context, types.CareerProjectionPrepare) (*types.CareerProjectionIntent, error)
	Confirm(context.Context, types.CareerProjectionConfirm) (*types.CareerMemoryProjection, error)
	Revoke(context.Context, string) (*types.CareerMemoryProjection, error)
	Resolve(context.Context, string, string, string) (*types.CareerMemorySnapshot, error)
	Claim(context.Context) (*types.CareerProjectionLease, error)
	Work(context.Context, types.CareerProjectionLease, string) (*types.CareerMemoryProjection, error)
	ConsumeWrite(context.Context, types.CareerProjectionLease, string) (*types.CareerMemorySnapshot, error)
	Complete(context.Context, types.CareerProjectionLease, types.CareerProjectionObservation, bool) error
}
