package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerKnowledgeRepository interface {
	Inspect(context.Context) (*types.CareerKnowledgeCapabilities, error)
	Sources(context.Context, int, int) ([]types.CareerKnowledgeSource, int64, error)
	Source(context.Context, string) (*types.CareerKnowledgeSource, error)
}
type CareerKnowledgeService interface {
	Capabilities(context.Context) (*types.CareerKnowledgeCapabilities, error)
	Sources(context.Context, int, int) ([]types.CareerKnowledgeSource, int64, error)
	Source(context.Context, string) (*types.CareerKnowledgeSource, error)
	Publish(context.Context, types.CareerKnowledgePublish) (*types.CareerKnowledgeSource, error)
	Revoke(context.Context, string, int64) (*types.CareerKnowledgeSource, error)
	Search(context.Context, types.CareerKnowledgeSearch) ([]types.CareerNativeIndexHit, error)
}
