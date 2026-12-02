package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerMemoryRepository interface {
	Create(context.Context, types.CareerMemoryCreate) (*types.CareerMemoryView, error)
	Get(context.Context, string, int64) (*types.CareerMemoryView, error) // revision0 latest
	List(context.Context, int, int) ([]types.CareerMemorySummary, int64, error)
	Revisions(context.Context, string, int, int) ([]types.CareerMemoryRevisionSummary, int64, error)
	Edit(context.Context, string, types.CareerMemoryEdit) (*types.CareerMemoryView, error)
	Confirm(context.Context, string, types.CareerMemoryConfirm) (*types.CareerMemoryView, error)
	Reject(context.Context, string, types.CareerMemoryDelete) (*types.CareerMemoryDeletionResult, error)
	Delete(context.Context, string, types.CareerMemoryDelete) (*types.CareerMemoryDeletionResult, error)
}
type CareerMemoryService interface {
	Create(context.Context, types.CareerMemoryCreateWrite) (*types.CareerMemoryView, error)
	Get(context.Context, string, int64) (*types.CareerMemoryView, error)
	List(context.Context, int, int) ([]types.CareerMemorySummary, int64, error)
	Revisions(context.Context, string, int, int) ([]types.CareerMemoryRevisionSummary, int64, error)
	Edit(context.Context, string, types.CareerMemoryEditWrite) (*types.CareerMemoryView, error)
	Confirm(context.Context, string, types.CareerMemoryConfirmWrite) (*types.CareerMemoryView, error)
	Reject(context.Context, string, types.CareerMemoryDeleteWrite) (*types.CareerMemoryDeletionResult, error)
	Delete(context.Context, string, types.CareerMemoryDeleteWrite) (*types.CareerMemoryDeletionResult, error)
}
