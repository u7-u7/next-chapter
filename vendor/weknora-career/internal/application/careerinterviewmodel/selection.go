package careerinterviewmodel

import (
	"context"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// Selection contains only the safe disclosure and opaque frozen native fingerprint.
type Selection = careermodelsnapshot.Disclosure

func Select(ctx context.Context, models interfaces.ModelService, c Config, id string) (*Selection, error) {
	scope, err := types.CareerScopeFromContext(ctx)
	if err != nil {
		return nil, Forbidden
	}
	allowed := false
	for _, modelID := range c.AllowedModelIDs {
		if modelID == id && id != "" {
			allowed = true
			break
		}
	}
	if !c.Enabled || !allowed || models == nil {
		return nil, Unavailable
	}
	m, err := models.GetModelByID(api.WithPrivateModelCall(ctx), id)
	if err != nil || m == nil {
		return nil, Unavailable
	}
	frozen, err := careermodelsnapshot.Freeze(m)
	if err != nil {
		return nil, Unavailable
	}
	disclosure, err := frozen.Disclosure(scope, id)
	if err != nil {
		return nil, Unavailable
	}
	return disclosure, nil
}

// SnapshotDigest uses the shared frozen native fingerprint; hashing is not authorization.
func SnapshotDigest(model *types.Model) (string, error) {
	digest, err := careermodelsnapshot.Fingerprint(model)
	if err != nil {
		return "", Unavailable
	}
	return digest, nil
}
