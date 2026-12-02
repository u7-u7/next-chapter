package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerCompositionRepository interface {
	Review(context.Context, string, int, []types.CareerCompositionBlock) (*types.CareerComposition, error)
	Sources(context.Context, string, int, string, int) (*types.CareerMatchSources, error)
	Create(context.Context, types.CareerCompositionCreate) (*types.CareerComposition, error)
	Get(context.Context, string, int) (*types.CareerComposition, error)
	List(context.Context, int, int) ([]*types.CareerCompositionSummary, int64, error)
	Revisions(context.Context, string, int, int) ([]*types.CareerCompositionRevisionSummary, int64, error)
	Delete(context.Context, string, int) error
}
type CareerCompositionService interface {
	Review(context.Context, string, types.CareerCompositionReviewWrite) (*types.CareerComposition, error)
	Create(context.Context, types.CareerCompositionCreateWrite) (*types.CareerComposition, error)
	Get(context.Context, string, int) (*types.CareerComposition, error)
	List(context.Context, int, int) ([]*types.CareerCompositionSummary, int64, error)
	Revisions(context.Context, string, int, int) ([]*types.CareerCompositionRevisionSummary, int64, error)
	Delete(context.Context, string, int) error
}
