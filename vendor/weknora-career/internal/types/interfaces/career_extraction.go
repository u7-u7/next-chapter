package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/hibiken/asynq"
	"time"
)

type CareerExtractionParser interface {
	Configured() bool
	CheckReady(context.Context) error
	Version() string
	Parse(context.Context, []byte, string) (*types.ReadResult, error)
}
type CareerExtractionRepository interface {
	Create(context.Context, types.CareerExtractionCreate) (*types.CareerExtractionRun, error)
	Get(context.Context, string) (*types.CareerExtractionRun, error)
	List(context.Context, string, string, int, int) ([]*types.CareerExtractionRun, int64, error) // legacy resume-only wrapper
	ListForKind(ctx context.Context, kind, documentID, versionID string, limit, offset int) ([]*types.CareerExtractionRun, int64, error)
	Output(context.Context, string) (*types.CareerExtractionOutput, error)
	Cancel(context.Context, string, time.Time) (*types.CareerExtractionRun, error)
	// Worker methods reject caller-bearing contexts. Run identity/owner/source and
	// current membership come solely from persisted rows, never a queue payload.
	Claim(context.Context, string, time.Time) (*types.CareerExtractionLease, error)
	Complete(context.Context, string, string, string, string, *types.CareerExtractionOutput, time.Time) (bool, error)
	CheckLease(context.Context, string, string, time.Time) (bool, error)
	Reconcile(context.Context, time.Time, int) ([]*types.CareerExtractionRun, error)
}
type CareerExtractionService interface {
	Capabilities(context.Context) (*types.CareerExtractionCapabilities, error)
	Start(context.Context, string, string, types.CareerExtractionWrite) (*types.CareerExtractionRun, error) // legacy resume-only wrapper
	StartForKind(ctx context.Context, kind, documentID, versionID string, input types.CareerExtractionWrite) (*types.CareerExtractionRun, error)
	Retry(context.Context, string, types.CareerExtractionWrite) (*types.CareerExtractionRun, error)
	Get(context.Context, string) (*types.CareerExtractionRun, error)
	List(context.Context, string, string, int, int) ([]*types.CareerExtractionRun, int64, error) // legacy resume-only wrapper
	ListForKind(ctx context.Context, kind, documentID, versionID string, limit, offset int) ([]*types.CareerExtractionRun, int64, error)
	Output(context.Context, string) (*types.CareerExtractionOutput, error)
	Cancel(context.Context, string) (*types.CareerExtractionRun, error)
	Handle(context.Context, *asynq.Task) error
	Reconcile(context.Context) error
}
