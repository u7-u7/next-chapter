package service

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type careerPreferencesService struct {
	repo    interfaces.CareerPreferencesRepository
	catalog interfaces.CareerPreferenceModelCatalog
}

func NewCareerPreferencesService(repo interfaces.CareerPreferencesRepository, catalog interfaces.CareerPreferenceModelCatalog) interfaces.CareerPreferencesService {
	return &careerPreferencesService{repo, catalog}
}
func (s *careerPreferencesService) page(ctx context.Context, v *types.CareerPreferenceView) (*types.CareerPreferencePage, error) {
	result := &types.CareerPreferencePage{CareerPreferenceView: *v, Models: []types.CareerPreferenceModelChoice{}}
	models, e := s.catalog.Choices(ctx)
	if errors.Is(e, types.ErrCareerUnauthorized) || errors.Is(e, types.ErrCareerForbidden) || errors.Is(e, types.ErrCareerNotFound) {
		return nil, e
	}
	if e == nil {
		result.Models = models
		result.ModelsAvailable = true
	}
	return result, nil
}
func (s *careerPreferencesService) Get(ctx context.Context) (*types.CareerPreferencePage, error) {
	v, e := s.repo.Get(ctx)
	if e != nil {
		return nil, e
	}
	return s.page(ctx, v)
}
func (s *careerPreferencesService) Put(ctx context.Context, in types.CareerPreferenceWrite) (*types.CareerPreferencePage, error) {
	before, e := s.repo.Get(ctx)
	if e != nil {
		return nil, e
	}
	// Clearing/retaining a choice and withdrawing privacy permission must work
	// even if deployment model discovery is currently unavailable.
	if in.PreferredChatModelID != "" && in.PreferredChatModelID != before.Preferences.PreferredChatModelID {
		models, e := s.catalog.Choices(ctx)
		if e != nil {
			return nil, e
		}
		allowed := false
		for _, m := range models {
			if m.ID == in.PreferredChatModelID {
				allowed = true
			}
		}
		if !allowed {
			return nil, types.ErrCareerPreferencesInvalid
		}
	}
	v, e := s.repo.Put(ctx, in)
	if e != nil {
		return nil, e
	}
	return s.page(ctx, v)
}

type careerPreferenceModelCatalog struct {
	composition *CareerGenerationCapabilitiesService
	interview   interfaces.CareerInterviewGenerationService
	roadmap     interfaces.CareerRoadmapGenerationService
	answer      *CareerAnswerService
	diagnosis   interfaces.CareerDiagnosisService
	research    *CareerAgentService
}

func NewCareerPreferenceModelCatalog(c *CareerGenerationCapabilitiesService, i interfaces.CareerInterviewGenerationService, r interfaces.CareerRoadmapGenerationService, a *CareerAnswerService, diagnosis interfaces.CareerDiagnosisService, research *CareerAgentService) interfaces.CareerPreferenceModelCatalog {
	return &careerPreferenceModelCatalog{composition: c, interview: i, roadmap: r, answer: a, diagnosis: diagnosis, research: research}
}
func (c *careerPreferenceModelCatalog) Choices(ctx context.Context) ([]types.CareerPreferenceModelChoice, error) {
	a, e := c.composition.Capabilities(ctx)
	if e != nil {
		return nil, e
	}
	b, e := c.interview.Capabilities(ctx)
	if e != nil {
		return nil, e
	}
	d, e := c.roadmap.Capabilities(ctx)
	if e != nil {
		return nil, e
	}
	result := []types.CareerPreferenceModelChoice{}
	seen := map[string]bool{}
	add := func(id, provider, name, destination string) {
		if !seen[id] {
			seen[id] = true
			result = append(result, types.CareerPreferenceModelChoice{ID: id, Provider: provider, ModelName: name, Destination: destination})
		}
	}
	for _, m := range a.Models {
		add(m.ID, m.Provider, m.ModelName, m.Destination)
	}
	// Discover wording through its actual independent operation. Do not enable
	// ordering to expose these models, or consult a disabled optional purpose.
	if c.composition != nil && c.composition.rewriteConfig.Enabled {
		rewrite, e := c.composition.Capabilities(ctx, types.CareerGenerationRewrite)
		if e != nil {
			return nil, e
		}
		for _, m := range rewrite.Models {
			add(m.ID, m.Provider, m.ModelName, m.Destination)
		}
	}
	for _, m := range b.Models {
		add(m.ID, m.Provider, m.ModelName, m.Destination)
	}
	for _, m := range d.Models {
		add(m.ID, m.Provider, m.ModelName, m.Destination)
	}
	if c.answer != nil {
		a, e := c.answer.Capabilities(ctx)
		if e != nil {
			return nil, e
		}
		for _, m := range a.Models {
			add(m.ID, m.Provider, m.ModelName, m.Destination)
		}
	}
	if c.diagnosis != nil {
		diagnosis, e := c.diagnosis.Capabilities(ctx)
		if e != nil {
			return nil, e
		}
		for _, m := range diagnosis.Models {
			add(m.ID, m.Provider, m.ModelName, m.Destination)
		}
	}
	if c.research != nil {
		research, e := c.research.Capabilities(ctx)
		if e != nil {
			return nil, e
		}
		// Metadata alone can exist while the required private retrieval is down.
		if research.Available {
			for _, m := range research.Models {
				add(m.ID, m.Provider, m.ModelName, m.Destination)
			}
		}
	}
	return result, nil
}
