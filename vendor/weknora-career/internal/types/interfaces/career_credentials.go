package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerCredentialRepository interface {
	List(context.Context) ([]types.CareerCredentialState, error)
	Put(context.Context, string, types.CareerCredentialWrite) (*types.CareerCredentialState, error)
	Resolve(context.Context, string) (*types.CareerCredentialMaterial, error)
	EncryptionAvailable() bool
}
type CareerCredentialService interface {
	Get(context.Context) (*types.CareerCredentialPage, error)
	Put(context.Context, string, types.CareerCredentialWrite) (*types.CareerCredentialState, error)
}
