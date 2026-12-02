package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"time"
)

type CareerGenerationRepository interface {
	Create(context.Context, types.CareerGenerationCreate) (*types.CareerGenerationRun, error)
	Get(context.Context, string) (*types.CareerGenerationRun, error)
	List(context.Context, string, int, int, ...string) ([]*types.CareerGenerationRun, int64, error)
	Proposal(context.Context, string) (*types.CareerGenerationProposal, error)
	Cancel(context.Context, string, time.Time) (*types.CareerGenerationRun, error)
	// Worker calls reject caller-bearing contexts. Persisted ownership, exact
	// sources and live membership govern every action; queue messages carry ID only.
	Claim(context.Context, string, time.Time) (*types.CareerGenerationLease, error)
	ConsumeSend(context.Context, string, string, string, string, time.Time) (bool, error)
	// ContinueSend authorizes only an already consumed, still-live lease.
	ContinueSend(context.Context, string, string, time.Time) (bool, error)
	Complete(context.Context, types.CareerGenerationCompletion, time.Time) (bool, error)
	// Dispatch only unconsumed queued runs. Expired consumed runs become unknown,
	// never queued; explicit new Create with ParentRunID is the only retry path.
	Reconcile(context.Context, time.Time, int) ([]*types.CareerGenerationRun, error)
}
