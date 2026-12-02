package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

// CareerSourceTextRepository never expires, queues, retries or parses a run.
// Snapshot checks the current owner/member and immutable source/output chain.
type CareerSourceTextRepository interface {
	Snapshot(context.Context, string) (*types.CareerSourceTextSnapshot, error)
}

type CareerSourceTextExportService interface {
	DOCX(context.Context, string) ([]byte, error)
}
