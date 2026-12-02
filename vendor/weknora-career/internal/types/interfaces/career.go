package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

// CareerRepository must resolve tenant+subject from context on every operation,
// including writes, revision conflict checks, counts and pagination.
type CareerRepository interface {
	GetProfile(context.Context) (*types.CareerProfile, error)
	PutProfile(context.Context, types.CareerProfileFields, int64) (*types.CareerProfile, error)
	ListGoals(context.Context, int, int) ([]*types.CareerGoal, int64, error)
	CreateGoal(context.Context, types.CareerGoalFields) (*types.CareerGoal, error)
	UpdateGoal(context.Context, string, types.CareerGoalFields, int64) (*types.CareerGoal, error)
	DeleteGoal(context.Context, string, int64) error
	Dashboard(context.Context) (*types.CareerDashboard, error)
}

type CareerService interface {
	Capabilities(context.Context) (*types.CareerCapabilities, error)
	GetProfile(context.Context) (*types.CareerProfile, error)
	PutProfile(context.Context, types.CareerProfileWrite) (*types.CareerProfile, error)
	ListGoals(context.Context, int, int) ([]*types.CareerGoal, int64, error)
	CreateGoal(context.Context, types.CareerGoalFields) (*types.CareerGoal, error)
	UpdateGoal(context.Context, string, types.CareerGoalUpdate) (*types.CareerGoal, error)
	DeleteGoal(context.Context, string, int64) error
	Dashboard(context.Context) (*types.CareerDashboard, error)
}
