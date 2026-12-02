package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"time"
)

type CareerInterviewGenerationRepository interface {
	IssueIntent(context.Context, types.CareerInterviewIntentIssue) (*types.CareerInterviewIntentView, error)
	GetIntent(context.Context, string) (*types.CareerInterviewIntentView, error)
	ConfirmIntent(context.Context, types.CareerInterviewIntentConfirm) (*types.CareerInterviewRunRecord, error)
	GetRun(context.Context, string) (*types.CareerInterviewRunRecord, error)
	GetRunByIntent(context.Context, string, string) (*types.CareerInterviewRunRecord, error)
	ListRuns(context.Context, string, int, int) ([]types.CareerInterviewRunRecord, int64, error)
	Output(context.Context, string) (*types.CareerInterviewGenerationOutput, error)
	CancelRun(context.Context, string, time.Time) (*types.CareerInterviewRunRecord, error)
	// Worker methods reject caller-bearing contexts and derive owner only from persistent run.
	Claim(context.Context, string, time.Time) (*types.CareerInterviewGenerationLease, error)
	ConsumeSend(context.Context, types.CareerInterviewSendBinding, time.Time) (bool, error)
	ContinueSend(context.Context, types.CareerInterviewSendBinding, time.Time) (bool, error)
	Complete(context.Context, types.CareerInterviewGenerationComplete, time.Time) (bool, error)
	Reconcile(context.Context, time.Time, int) ([]types.CareerInterviewRunRecord, error)
}
