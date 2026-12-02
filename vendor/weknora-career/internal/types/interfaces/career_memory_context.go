package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

// Constructors: repository.NewCareerDeletionImpactRepository(db),
// service.NewCareerDeletionImpactService(repo). Independent of legacy interfaces.
type CareerDeletionImpactRepository interface {
	Preview(context.Context, types.CareerDeletionPreviewCreate) (*types.CareerDeletionImpactPreview, error)
	GetPreview(context.Context, string) (*types.CareerDeletionImpactPreview, error)
	Apply(context.Context, types.CareerDeletionApply) (*types.CareerDeletionResult, error)
}
type CareerDeletionImpactService interface {
	Preview(context.Context, types.CareerDeletionPreviewWrite) (*types.CareerDeletionImpactPreview, error)
	GetPreview(context.Context, string) (*types.CareerDeletionImpactPreview, error)
	Apply(context.Context, string, types.CareerDeletionApplyWrite) (*types.CareerDeletionResult, error)
}

// New separate public history contract avoids ever exposing erased ordinary DTOs.
// Repository/service implementations can expose it alongside legacy interfaces.
type CareerInterviewContextHistoryRepository interface {
	ListContextRuns(context.Context, string, int, int) ([]types.CareerInterviewRunHistoryItem, int64, error)
}
type CareerInterviewContextHistoryService interface {
	ListContextRuns(context.Context, string, int, int) ([]types.CareerInterviewRunHistoryItem, int64, error)
}
