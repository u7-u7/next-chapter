package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

// History has no send, retry, parent selection or mutation capability.
type CareerGenerationHistoryService interface {
	List(context.Context, string, int, int, ...string) ([]*types.CareerGenerationRun, int64, error)
}
