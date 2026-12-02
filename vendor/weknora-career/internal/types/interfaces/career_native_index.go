package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// Dedicated publication authority. The legacy SEARCH callback is never used
// for writes. Not registered in production until retrieval/cleanup acceptance.
type CareerNativeIndexRepository interface {
	Publish(context.Context, types.CareerNativeIndexPublish) (*types.CareerNativeIndexPublication, error)
	Search(context.Context, types.CareerNativeIndexSearch) ([]types.CareerNativeIndexHit, error)
}
