package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerRoadmapResourceChecker interface {
	Check(context.Context, string) types.CareerRoadmapResourceProbe
}
type CareerRoadmapResourceService interface {
	Capabilities(context.Context, string, int64) (*types.CareerRoadmapResourceCapabilities, error)
	Check(context.Context, string, types.CareerRoadmapResourceCheckWrite) (*types.CareerRoadmapResourceCheck, error)
}
