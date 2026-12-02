package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"time"
)

// Separate from low-level worker repository: HTTP must use this consent boundary,
// not construct a CareerGenerationCreate with client-supplied digest fields.
type CareerGenerationIntentRepository interface {
	Issue(context.Context, types.CareerGenerationIntentIssue) (*types.CareerGenerationIntentView, error)
	Get(context.Context, string, time.Time) (*types.CareerGenerationIntentView, error)
	Confirm(context.Context, types.CareerGenerationIntentConfirm) (*types.CareerGenerationRun, error)
}
