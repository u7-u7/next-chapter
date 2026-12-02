package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerEvaluationRunRepository interface {
	Authorize(context.Context) error
	Available(context.Context) (bool, error)
	Issue(context.Context, types.CareerEvaluationRunIssue) (*types.CareerEvaluationRun, error)
	Get(context.Context, string) (*types.CareerEvaluationRun, error)
	AnswerInputs(context.Context, string, string) (*types.CareerEvaluationAnswerInputs, error)
	List(context.Context, string, int, int) ([]types.CareerEvaluationRun, int64, error)
	Confirm(context.Context, types.CareerEvaluationRunConfirm) (*types.CareerEvaluationRun, bool, error)
	Cancel(context.Context, string) (*types.CareerEvaluationRun, error)
	Claim(context.Context, string, string) (*types.CareerEvaluationRunLease, error)
	Native(context.Context, types.CareerEvaluationRunLease, string) error
	Consume(context.Context, types.CareerEvaluationRunLease, string) (*types.CareerEvaluationRunDispatch, error)
	Check(context.Context, types.CareerEvaluationRunLease, string, string) error
	Complete(context.Context, types.CareerEvaluationRunLease, string, string, []types.CareerEvaluationRankedHit, float64, string) error
	Release(context.Context, types.CareerEvaluationRunLease) error
	Fail(context.Context, types.CareerEvaluationRunLease, string) error
	Pending(context.Context) ([]string, error)
}
type CareerEvaluationRunService interface {
	Capabilities(context.Context) (*types.CareerEvaluationRunCapabilities, error)
	Issue(context.Context, string, types.CareerEvaluationRunIssueWrite) (*types.CareerEvaluationRun, error)
	Get(context.Context, string) (*types.CareerEvaluationRun, error)
	AnswerInputs(context.Context, string, string) (*types.CareerEvaluationAnswerInputs, error)
	List(context.Context, string, int, int) ([]types.CareerEvaluationRun, int64, error)
	Confirm(context.Context, string, types.CareerEvaluationRunConfirmWrite) (*types.CareerEvaluationRun, error)
	Cancel(context.Context, string) (*types.CareerEvaluationRun, error)
}
