package service

import (
	"context"
	"errors"
	model "github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
)

// Readiness depends only on owner storage, immutable deployment policy and the
// private model catalog, never KnowledgeService or the answer execution service.
// It does not authorize a send or indicate semantic quality/budget permission.
type careerReadinessStorage interface{ Available(context.Context) error }
type CareerAnswerReadiness struct {
	repo   careerReadinessStorage
	models *CareerPrivateModels
	config model.Config
}

func NewCareerAnswerReadiness(r careerReadinessStorage, m *CareerPrivateModels, c model.Config) *CareerAnswerReadiness {
	c.AllowedModelIDs = append([]string(nil), c.AllowedModelIDs...)
	return &CareerAnswerReadiness{r, m, c}
}
func (s *CareerAnswerReadiness) selected(ctx context.Context, id string) (*careermodelsnapshot.Disclosure, string, error) {
	if _, e := types.CareerScopeFromContext(ctx); e != nil {
		return nil, "", e
	}
	allowed := false
	for _, candidate := range s.config.AllowedModelIDs {
		if id != "" && id == candidate {
			allowed = true
		}
	}
	if !s.config.Enabled || !allowed || s.models == nil {
		return nil, "", types.ErrCareerNativeIndexUnavailable
	}
	m, e := s.models.GetModelByID(api.WithPrivateModelCall(ctx), id)
	if e != nil || m == nil {
		return nil, "", types.ErrCareerNativeIndexUnavailable
	}
	f, e := careermodelsnapshot.Freeze(m)
	if e != nil {
		return nil, "", types.ErrCareerNativeIndexUnavailable
	}
	scope, _ := types.CareerScopeFromContext(ctx)
	d, e := f.Disclosure(scope, id)
	if e != nil || !credentialDestinationSafe(d.Destination) {
		return nil, "", types.ErrCareerNativeIndexUnavailable
	}
	return d, m.CareerCredentialBinding, nil
}
func (s *CareerAnswerReadiness) Inspect(ctx context.Context) (*types.CareerAnswerCapabilities, error) {
	if _, e := types.CareerScopeFromContext(ctx); e != nil {
		return nil, e
	}
	out := &types.CareerAnswerCapabilities{Reason: "disabled", Models: []types.CareerPreferenceModelChoice{}}
	if !s.config.Enabled {
		return out, nil
	}
	if e := s.repo.Available(ctx); e != nil {
		if errors.Is(e, types.ErrCareerNativeIndexUnavailable) {
			out.Reason = "storage_unavailable"
			return out, nil
		}
		return nil, e
	}
	seen := map[string]bool{}
	for _, id := range s.config.AllowedModelIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		d, _, e := s.selected(ctx, id)
		if e == nil {
			out.Models = append(out.Models, types.CareerPreferenceModelChoice{ID: id, Provider: d.Provider, ModelName: d.ModelName, Destination: d.Destination})
		}
	}
	out.Available = len(out.Models) > 0
	out.Reason = "model_unavailable"
	if out.Available {
		out.Reason = "ready"
	}
	return out, nil
}
