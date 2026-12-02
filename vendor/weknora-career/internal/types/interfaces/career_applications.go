package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

// Request keys here are trusted canonical UUID hashes, never HTTP-supplied digests.
type CareerApplicationRepository interface {
	List(context.Context, string, int, int) ([]*types.CareerApplication, int64, error)
	Get(context.Context, string) (*types.CareerApplication, error)
	Create(context.Context, types.CareerApplicationFields, string) (*types.CareerApplication, error)
	Update(context.Context, string, int64, types.CareerApplicationFields) (*types.CareerApplication, error)
	Delete(context.Context, string, int64) error
	ListItems(context.Context, string, int, int) ([]*types.CareerApplicationItem, int64, error)
	GetItem(context.Context, string, string) (*types.CareerApplicationItem, error)
	CreateItem(context.Context, string, types.CareerApplicationItemFields, string) (*types.CareerApplicationItem, error)
	UpdateItem(context.Context, string, string, int64, types.CareerApplicationItemFields) (*types.CareerApplicationItem, error)
	DeleteItem(context.Context, string, string, int64) error
	History(context.Context, string, int, int) ([]*types.CareerApplicationEvent, int64, error)
}
