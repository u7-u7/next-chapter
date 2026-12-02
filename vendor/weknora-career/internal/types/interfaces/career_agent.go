package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerAgentRepository interface {
	Available(context.Context) error
	Create(context.Context, types.CareerAgentCreate) (*types.CareerAgentSessionRecord, error)
	Get(context.Context, string) (*types.CareerAgentBundle, error)
	Recent(context.Context) ([]types.CareerAgentSessionRecord, error)
	Issue(context.Context, string, int64, types.CareerAgentStepPrepare) (*types.CareerAgentStepRecord, error)
	Consume(context.Context, string, string, string) (*types.CareerAgentDispatch, error)
	Continue(context.Context, types.CareerAgentBinding) error
	AcceptModel(context.Context, types.CareerAgentBinding, []byte) error
	Observe(context.Context, types.CareerAgentBinding, string, []byte) error
	Fail(context.Context, types.CareerAgentBinding, string) error
	Cancel(context.Context, string, int64) error
	Delete(context.Context, string) error
	DeleteAtRevision(context.Context, string, int64) error
}
