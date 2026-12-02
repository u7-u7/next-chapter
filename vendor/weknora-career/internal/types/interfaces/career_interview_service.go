package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

// No PreparedSources or question-generation ingress in the public service.
type CareerInterviewService interface {
	Create(context.Context, types.CareerInterviewCreateWrite) (*types.CareerInterviewView, error)
	Get(context.Context, string) (*types.CareerInterviewView, error)
	List(context.Context, string, string, int, int) ([]*types.CareerInterviewSession, int64, error)
	Answer(context.Context, string, types.CareerInterviewAnswerWrite) (*types.CareerInterviewAnswerResult, error)
	End(context.Context, string, int64) (*types.CareerInterviewSession, error)
	Cancel(context.Context, string, int64) (*types.CareerInterviewSession, error)
	Delete(context.Context, string, int64) error
}
