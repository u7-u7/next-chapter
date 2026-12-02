package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

// This narrow capability deliberately is not part of the public review service.
type CareerApprovedPreviewRepository interface {
	ApprovedPreview(context.Context, string, ...string) (*types.CareerApprovedPreview, error)
}
