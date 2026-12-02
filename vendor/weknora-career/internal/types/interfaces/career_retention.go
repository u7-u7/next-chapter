package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerRetentionRepository interface {
	Get(context.Context) (*types.CareerRetentionPage, error)
	SetDisabled(context.Context, types.CareerRetentionSettingsWrite) (*types.CareerRetentionPage, error)
	Preview(context.Context, types.CareerRetentionSettingsWrite) (*types.CareerRetentionPreview, error)
	GetPreview(context.Context, string) (*types.CareerRetentionPreview, error)
	Confirm(context.Context, string, types.CareerRetentionConfirm) (*types.CareerRetentionConfirmation, error)
	PurgeExpiredPreviews(context.Context) error
	Sweep(context.Context) (bool, error)
}

type CareerRetentionService interface {
	Get(context.Context) (*types.CareerRetentionPage, error)
	SetDisabled(context.Context, types.CareerRetentionSettingsWrite) (*types.CareerRetentionPage, error)
	Preview(context.Context, types.CareerRetentionSettingsWrite) (*types.CareerRetentionPreview, error)
	GetPreview(context.Context, string) (*types.CareerRetentionPreview, error)
	Confirm(context.Context, string, types.CareerRetentionConfirmWrite) (*types.CareerRetentionConfirmation, error)
}
