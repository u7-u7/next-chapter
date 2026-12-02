package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerMatchRepository interface {
	Sources(context.Context, string, int, string, int) (*types.CareerMatchSources, error)
	Create(context.Context, types.CareerMatchCreate) (*types.CareerMatchReport, error)
	Get(context.Context, string, int) (*types.CareerMatchReport, error)
	List(context.Context, int, int) ([]*types.CareerMatchSummary, int64, error)
	Review(context.Context, string, int, types.CareerMatchContent) (*types.CareerMatchReport, error)
	Revisions(context.Context, string, int, int) ([]*types.CareerMatchRevisionSummary, int64, error)
	Delete(context.Context, string, int) error
}
type CareerMatchService interface {
	Create(context.Context, types.CareerMatchCreateWrite) (*types.CareerMatchReport, error)
	Get(context.Context, string, int) (*types.CareerMatchReport, error)
	List(context.Context, int, int) ([]*types.CareerMatchSummary, int64, error)
	Review(context.Context, string, types.CareerMatchReviewWrite) (*types.CareerMatchReport, error)
	Revisions(context.Context, string, int, int) ([]*types.CareerMatchRevisionSummary, int64, error)
	Delete(context.Context, string, int) error
}
