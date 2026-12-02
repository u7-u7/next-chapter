package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerPreferencesRepository interface {
	Get(context.Context) (*types.CareerPreferenceView, error)
	Put(context.Context, types.CareerPreferenceWrite) (*types.CareerPreferenceView, error)
}
type CareerPreferencesService interface {
	Get(context.Context) (*types.CareerPreferencePage, error)
	Put(context.Context, types.CareerPreferenceWrite) (*types.CareerPreferencePage, error)
}
type CareerPreferenceModelCatalog interface {
	Choices(context.Context) ([]types.CareerPreferenceModelChoice, error)
}
