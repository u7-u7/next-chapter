package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerKnowledgeRangeRepository interface {
	Read(context.Context, string, int64, int, int) (*types.CareerNativeIndexHit, error)
}
