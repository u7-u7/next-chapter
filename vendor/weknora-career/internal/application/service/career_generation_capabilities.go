package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/application/careerrewritemodel"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type CareerGenerationModelChoice struct {
	ID          string `json:"id"`
	Provider    string `json:"provider"`
	ModelName   string `json:"model_name"`
	Destination string `json:"destination"`
}
type CareerGenerationCapabilities struct {
	Operation string                        `json:"operation,omitempty"`
	Available bool                          `json:"available"`
	Reason    string                        `json:"reason"`
	Models    []CareerGenerationModelChoice `json:"models"`
}
type CareerGenerationCapabilitiesService struct {
	members       interfaces.CareerRepository
	models        interfaces.ModelService
	config        careercompositionmodel.Config
	rewriteConfig careerrewritemodel.Config
}

func NewCareerGenerationCapabilitiesService(members interfaces.CareerRepository, models interfaces.ModelService, config careercompositionmodel.Config, rewrite ...careerrewritemodel.Config) *CareerGenerationCapabilitiesService {
	config.AllowedModelIDs = append([]string(nil), config.AllowedModelIDs...)
	var textConfig careerrewritemodel.Config
	if len(rewrite) == 1 {
		textConfig = rewrite[0]
		textConfig.AllowedModelIDs = append([]string(nil), textConfig.AllowedModelIDs...)
	}
	return &CareerGenerationCapabilitiesService{members: members, models: models, config: config, rewriteConfig: textConfig}
}
func (s *CareerGenerationCapabilitiesService) Capabilities(ctx context.Context, operations ...string) (*CareerGenerationCapabilities, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	out := &CareerGenerationCapabilities{Reason: "disabled", Models: []CareerGenerationModelChoice{}}
	if len(operations) > 1 {
		return nil, types.ErrCareerGenerationInvalid
	}
	if len(operations) == 1 {
		out.Operation = operations[0]
	}
	if out.Operation != "" && out.Operation != types.CareerGenerationRewrite {
		return nil, types.ErrCareerGenerationInvalid
	}
	if s == nil {
		return out, nil
	}
	cfg := s.config
	if out.Operation == types.CareerGenerationRewrite {
		if s.members == nil {
			return nil, careercompositionmodel.Unavailable
		}
		if _, err := s.members.GetProfile(ctx); err != nil {
			return nil, err
		}
		cfg = careercompositionmodel.Config{Enabled: s.rewriteConfig.Enabled, AllowedModelIDs: s.rewriteConfig.AllowedModelIDs, Timeout: s.rewriteConfig.Timeout}
	}
	if !cfg.Enabled {
		return out, nil
	}
	if s.members == nil || s.models == nil {
		out.Reason = "unavailable"
		return out, nil
	}
	// GetProfile is read-only, allows an absent profile, and requires an active
	// user, tenant and exact membership even when native RBAC is disabled.
	if out.Operation == "" {
		if _, err := s.members.GetProfile(ctx); err != nil {
			return nil, err
		}
	}
	seen := map[string]bool{}
	for _, id := range cfg.AllowedModelIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		selected, err := careercompositionmodel.Select(ctx, s.models, cfg, id)
		if err != nil {
			continue
		}
		out.Models = append(out.Models, CareerGenerationModelChoice{ID: selected.ModelID, Provider: selected.Provider, ModelName: selected.ModelName, Destination: selected.Destination})
	}
	out.Available = len(out.Models) > 0
	out.Reason = "no_available_models"
	if out.Available {
		out.Reason = ""
	}
	return out, nil
}
