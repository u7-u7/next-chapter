package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerRoadmapRepository interface {
	Create(context.Context, types.CareerRoadmapCreate) (*types.CareerRoadmapView, error)
	Get(context.Context, string, int64) (*types.CareerRoadmapView, error) // revision0 latest
	List(context.Context, int, int) ([]types.CareerRoadmapSummary, int64, error)
	Revisions(context.Context, string, int, int) ([]types.CareerRoadmapRevisionSummary, int64, error)
	Edit(context.Context, string, types.CareerRoadmapEdit) (*types.CareerRoadmapView, error)
	Preview(context.Context, string, types.CareerRoadmapPreviewWrite) (*types.CareerRoadmapPreview, error) // no writes
	Reschedule(context.Context, string, types.CareerRoadmapReschedule) (*types.CareerRoadmapView, error)
	Checkin(context.Context, string, types.CareerRoadmapCheckinCreate) (*types.CareerRoadmapView, error)
	Revoke(context.Context, string, string, types.CareerRoadmapCheckinRevoke) (*types.CareerRoadmapView, error)
	Delete(context.Context, string, types.CareerRoadmapDelete) error
}
type CareerRoadmapService interface {
	Create(context.Context, types.CareerRoadmapCreateWrite) (*types.CareerRoadmapView, error)
	Get(context.Context, string, int64) (*types.CareerRoadmapView, error)
	List(context.Context, int, int) ([]types.CareerRoadmapSummary, int64, error)
	Revisions(context.Context, string, int, int) ([]types.CareerRoadmapRevisionSummary, int64, error)
	Edit(context.Context, string, types.CareerRoadmapEditWrite) (*types.CareerRoadmapView, error)
	Preview(context.Context, string, types.CareerRoadmapPreviewWrite) (*types.CareerRoadmapPreview, error)
	Reschedule(context.Context, string, types.CareerRoadmapRescheduleWrite) (*types.CareerRoadmapView, error)
	Checkin(context.Context, string, types.CareerRoadmapCheckinWrite) (*types.CareerRoadmapView, error)
	Revoke(context.Context, string, string, types.CareerRoadmapRevokeWrite) (*types.CareerRoadmapView, error)
	Delete(context.Context, string, types.CareerRoadmapDeleteWrite) error
}
