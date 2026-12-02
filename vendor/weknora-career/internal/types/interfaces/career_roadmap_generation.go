package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"time"
)

type CareerRoadmapGenerationRepository interface {
	Authorize(context.Context) error
	IssueIntent(context.Context, types.CareerRoadmapGenerationIssue) (*types.CareerRoadmapGenerationRecord, error)
	Get(context.Context, string, time.Time) (*types.CareerRoadmapGenerationRecord, error)
	Confirm(context.Context, types.CareerRoadmapGenerationConfirm) (*types.CareerRoadmapGenerationRecord, bool, error)
	Continue(context.Context, string, time.Time) (bool, error)
	Complete(context.Context, string, *types.CareerRoadmapPlanContent, string, time.Time) (*types.CareerRoadmapGenerationRecord, error)
	Cancel(context.Context, string, time.Time) (*types.CareerRoadmapGenerationRecord, error)
}
type CareerRoadmapGenerationService interface {
	Capabilities(context.Context) (*types.CareerRoadmapGenerationCapabilities, error)
	IssueIntent(context.Context, string, types.CareerRoadmapGenerationIntentWrite) (*types.CareerRoadmapGenerationIntent, error)
	GetIntent(context.Context, string) (*types.CareerRoadmapGenerationIntent, error)
	ConfirmIntent(context.Context, string, types.CareerRoadmapGenerationConfirmWrite) (*types.CareerRoadmapGenerationRun, error)
	GetRun(context.Context, string) (*types.CareerRoadmapGenerationRun, error)
	Output(context.Context, string) (*types.CareerRoadmapGenerationOutput, error)
	CancelRun(context.Context, string) (*types.CareerRoadmapGenerationRun, error)
}
