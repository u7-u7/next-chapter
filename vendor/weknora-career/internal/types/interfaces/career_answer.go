package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

// Metadata-only readiness, independent of retrieval and answer execution. It
// must not be wired back to KnowledgeService through the full answer service.
type CareerAnswerReadiness interface {
	Inspect(context.Context) (*types.CareerAnswerCapabilities, error)
}

type CareerAnswerRepository interface {
	Available(context.Context) error
	Issue(context.Context, types.CareerAnswerPrepare) (*types.CareerAnswerView, error)
	IssueEvaluationPair(context.Context, types.CareerEvaluationAnswerPairPrepare) (*types.CareerEvaluationAnswerPairView, error)
	LatestEvaluationPair(context.Context, string, string) (*types.CareerEvaluationAnswerPairView, error)
	View(context.Context, string) (*types.CareerAnswerView, error)
	Recent(context.Context) ([]types.CareerAnswerView, error)
	Consume(context.Context, string, string, string) (*types.CareerAnswerDispatch, error)
	Continue(context.Context, types.CareerAnswerBinding) error
	Complete(context.Context, types.CareerAnswerBinding, []byte, *types.CareerAnswerTokenCounts) error
	Fail(context.Context, string, string) error
	FailInvalidOutput(context.Context, types.CareerAnswerBinding, *types.CareerAnswerTokenCounts) error
	Cancel(context.Context, string) (*types.CareerAnswerView, error)
	Delete(context.Context, string) error
	SettleExpiredSending(context.Context) (int64, error)
}
