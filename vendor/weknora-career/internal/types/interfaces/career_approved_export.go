package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

// Returns a fully buffered private DOCX only after final source/access recheck.
type CareerApprovedExportService interface {
	DOCX(context.Context, string, ...string) ([]byte, error)
	PDF(context.Context, string, ...string) ([]byte, error)
	TextPreview(context.Context, string, ...string) (*types.CareerApprovedTextView, error)
}
