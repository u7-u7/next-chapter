package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerVectorQueryRepository interface {
	Available(context.Context) error
	Issue(context.Context, types.CareerVectorQueryPrepare) (*types.CareerVectorQueryView, error)
	View(context.Context, string) (*types.CareerVectorQueryView, error)
	Recent(context.Context) ([]types.CareerVectorQueryView, error)
	Consume(context.Context, string, string, string) (*types.CareerVectorQueryDispatch, error)
	Complete(context.Context, string, string, []float32) error
	Fail(context.Context, string, string) error
	Result(context.Context, string, string) (*types.CareerVectorQueryResult, error)
	Progress(context.Context, string, string, string, int) (*types.CareerEmbeddingProgress, error)
}
type CareerVectorQueryService interface {
	Capabilities(context.Context) (*types.CareerVectorQueryCapabilities, error)
	Issue(context.Context, types.CareerVectorQueryIssue) (*types.CareerVectorQueryView, error)
	View(context.Context, string) (*types.CareerVectorQueryView, error)
	Recent(context.Context) ([]types.CareerVectorQueryView, error)
	Send(context.Context, string, bool, string) (*types.CareerVectorQueryResult, error)
	Result(context.Context, string) (*types.CareerVectorQueryResult, error)
	Progress(context.Context, string, string) (*types.CareerEmbeddingProgress, error)
}
