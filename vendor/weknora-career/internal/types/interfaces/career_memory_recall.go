package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerMemoryRecallRepository interface {
	PurgeExpired(context.Context) error
	Issue(context.Context, types.CareerRecallPrepare) (*types.CareerRecallView, error)
	View(context.Context, string) (*types.CareerRecallView, error)
	Recent(context.Context) ([]types.CareerRecallView, error)
	Consume(context.Context, string, string, string) (*types.CareerRecallDispatch, error)
	Check(context.Context, string, string) error
	Complete(context.Context, string, string, []types.CareerRecallCandidate) error
	Fail(context.Context, string, string) error
	Result(context.Context, string, string) (*types.CareerRecallResult, error)
	Delete(context.Context, string) error
}
