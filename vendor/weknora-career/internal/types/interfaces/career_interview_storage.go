package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

// No generated-question ingress: future fenced generation completion must own it.
type CareerInterviewRepository interface {
	Create(context.Context, types.CareerInterviewCreate) (*types.CareerInterviewView, error)
	Get(context.Context, string) (*types.CareerInterviewView, error)
	List(context.Context, string, string, int, int) ([]*types.CareerInterviewSession, int64, error)
	Answer(context.Context, string, types.CareerInterviewAnswer) (*types.CareerInterviewAnswerResult, error)
	End(context.Context, string, int64) (*types.CareerInterviewSession, error)
	Cancel(context.Context, string, int64) (*types.CareerInterviewSession, error)
	Delete(context.Context, string, int64) error
	PreparedSources(context.Context, string) (*types.CareerInterviewPreparedSources, error)
}
