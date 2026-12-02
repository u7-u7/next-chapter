package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

// Public orchestration excludes Claim/ConsumeSend/Complete and trusted permits.
type CareerInterviewGenerationService interface {
	Capabilities(context.Context) (*types.CareerInterviewGenerationCapabilities, error)
	Issue(context.Context, string, types.CareerInterviewIntentWrite) (*types.CareerInterviewIntentView, error)
	GetIntent(context.Context, string) (*types.CareerInterviewIntentView, error)
	Confirm(context.Context, string, types.CareerInterviewIntentConfirmWrite) (*types.CareerInterviewRunRecord, error)
	GetRun(context.Context, string) (*types.CareerInterviewRunRecord, error)
	GetRunByIntent(context.Context, string, string) (*types.CareerInterviewRunRecord, error)
	ListRuns(context.Context, string, int, int) ([]types.CareerInterviewRunRecord, int64, error)
	Output(context.Context, string) (*types.CareerInterviewGenerationOutput, error)
	Cancel(context.Context, string) (*types.CareerInterviewRunRecord, error)
}
