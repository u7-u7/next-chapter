package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerEmbeddingRepository interface {
	Available(context.Context) error
	Issue(context.Context, types.CareerEmbeddingPrepare) (*types.CareerEmbeddingIntentView, error)
	Intent(context.Context, string) (*types.CareerEmbeddingIntentView, error)
	Consume(context.Context, string, string, string) (*types.CareerEmbeddingDispatch, error)
	Complete(context.Context, string, string, [][]float32) (*types.CareerEmbeddingRunView, error)
	Fail(context.Context, string, string) (*types.CareerEmbeddingRunView, error)
	Run(context.Context, string) (*types.CareerEmbeddingRunView, error)
}
type CareerEmbeddingService interface {
	Capabilities(context.Context) (*types.CareerEmbeddingCapabilities, error)
	Issue(context.Context, types.CareerEmbeddingIssue) (*types.CareerEmbeddingIntentView, error)
	Intent(context.Context, string) (*types.CareerEmbeddingIntentView, error)
	Send(context.Context, string, bool, string) (*types.CareerEmbeddingRunView, error)
	Run(context.Context, string) (*types.CareerEmbeddingRunView, error)
}
