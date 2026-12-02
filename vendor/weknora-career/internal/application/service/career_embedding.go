package service

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type CareerEmbeddingConfig struct {
	Enabled         bool
	AllowedModelIDs []string
	Timeout         time.Duration
}

type careerEmbeddingService struct {
	repo   interfaces.CareerEmbeddingRepository
	models *CareerPrivateModels
	config CareerEmbeddingConfig
}

func NewCareerEmbeddingService(repo interfaces.CareerEmbeddingRepository, models *CareerPrivateModels, cfg CareerEmbeddingConfig) interfaces.CareerEmbeddingService {
	cfg.AllowedModelIDs = append([]string(nil), cfg.AllowedModelIDs...)
	return &careerEmbeddingService{repo, models, cfg}
}
func (s *careerEmbeddingService) selected(ctx context.Context, id string) (*embedding.PrivateTextSnapshot, *embedding.PrivateTextDisclosure, error) {
	return privateEmbeddingSelection(ctx, s.models, s.config, id)
}
func privateEmbeddingSelection(ctx context.Context, models *CareerPrivateModels, cfg CareerEmbeddingConfig, id string) (*embedding.PrivateTextSnapshot, *embedding.PrivateTextDisclosure, error) {
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, nil, e
	}
	allowed := false
	for _, candidate := range cfg.AllowedModelIDs {
		if id == candidate {
			allowed = true
		}
	}
	if !cfg.Enabled || !allowed || models == nil {
		return nil, nil, types.ErrCareerNativeIndexUnavailable
	}
	m, e := models.GetModelByID(api.WithPrivateModelCall(ctx), id)
	if e != nil {
		return nil, nil, types.ErrCareerNativeIndexUnavailable
	}
	f, e := embedding.FreezePrivateText(m)
	if e != nil {
		return nil, nil, types.ErrCareerNativeIndexUnavailable
	}
	v, e := f.Disclosure(scope, id)
	if e != nil {
		return nil, nil, types.ErrCareerNativeIndexUnavailable
	}
	return f, v, nil
}
func (s *careerEmbeddingService) Capabilities(ctx context.Context) (*types.CareerEmbeddingCapabilities, error) {
	if _, e := types.CareerScopeFromContext(ctx); e != nil {
		return nil, e
	}
	page := &types.CareerEmbeddingCapabilities{Reason: "disabled", Models: []types.CareerEmbeddingModelChoice{}}
	e := s.repo.Available(ctx)
	if e != nil && !errors.Is(e, types.ErrCareerNativeIndexUnavailable) {
		return nil, e
	}
	if !s.config.Enabled {
		return page, nil
	}
	if e != nil {
		page.Reason = "storage_unavailable"
		return page, nil
	}
	for _, id := range s.config.AllowedModelIDs {
		_, v, e := s.selected(ctx, id)
		if e != nil {
			continue
		}
		page.Models = append(page.Models, types.CareerEmbeddingModelChoice{ID: id, Provider: v.Provider, ModelName: v.ModelName, Destination: v.Destination, Dimensions: v.Dimensions, BatchSize: v.MaxBatchSize})
	}
	page.Available = len(page.Models) > 0
	page.Reason = "models_unavailable"
	if page.Available {
		page.Reason = "ready"
	}
	return page, nil
}
func (s *careerEmbeddingService) Issue(ctx context.Context, in types.CareerEmbeddingIssue) (*types.CareerEmbeddingIntentView, error) {
	if e := structureIdentity(ctx, in.PolicyID); e != nil {
		return nil, e
	}
	frozen, v, e := s.selected(ctx, in.ModelID)
	if e != nil {
		return nil, e
	}
	binding, e := frozen.CredentialBinding()
	if e != nil {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	return s.repo.Issue(ctx, types.CareerEmbeddingPrepare{CareerEmbeddingIssue: in, ModelDigest: v.Digest, Provider: v.Provider, ModelName: v.ModelName, Destination: v.Destination, Dimensions: v.Dimensions, BatchSize: v.MaxBatchSize, MaxInputRunes: v.MaxInputRunes, CredentialBinding: binding})
}
func (s *careerEmbeddingService) Intent(ctx context.Context, id string) (*types.CareerEmbeddingIntentView, error) {
	if e := structureIdentity(ctx, id); e != nil {
		return nil, e
	}
	return s.repo.Intent(ctx, id)
}
func (s *careerEmbeddingService) Run(ctx context.Context, id string) (*types.CareerEmbeddingRunView, error) {
	if e := structureIdentity(ctx, id); e != nil {
		return nil, e
	}
	return s.repo.Run(ctx, id)
}
func (s *careerEmbeddingService) failed(ctx context.Context, id, code string) (*types.CareerEmbeddingRunView, error) {
	// Even a disconnected HTTP caller needs a durable unknown outcome. This
	// fresh bounded transaction still rechecks the current owner/membership.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return s.repo.Fail(cleanup, id, code)
}
func (s *careerEmbeddingService) Send(ctx context.Context, id string, approved bool, key string) (*types.CareerEmbeddingRunView, error) {
	if e := structureIdentity(ctx, id); e != nil {
		return nil, e
	}
	if !approved {
		return nil, types.ErrCareerNativeInvalid
	}
	key, e := applicationKey(key)
	if e != nil {
		return nil, types.ErrCareerNativeInvalid
	}
	preview, e := s.repo.Intent(ctx, id)
	if e != nil {
		return nil, e
	}
	// A consumed intent is a receipt lookup, including after credential changes.
	// Reading this receipt can never repeat an already possible transmission.
	if preview.Consumed && preview.RunID != nil {
		return s.repo.Run(ctx, *preview.RunID)
	}
	frozen, v, e := s.selected(ctx, preview.ModelID)
	if e != nil {
		return nil, e
	}
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, e
	}
	client, e := frozen.NewClient(scope, preview.ModelID)
	if e != nil {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	dispatch, e := s.repo.Consume(ctx, id, v.Digest, key)
	if e != nil {
		return nil, e
	}
	if dispatch.Replayed {
		return &dispatch.Run, nil
	}
	return s.transmit(ctx, client, v, dispatch)
}
func (s *careerEmbeddingService) transmit(ctx context.Context, client *embedding.PrivateTextClient, model *embedding.PrivateTextDisclosure, dispatch *types.CareerEmbeddingDispatch) (*types.CareerEmbeddingRunView, error) {
	limit := s.config.Timeout
	if limit <= 0 || limit > 30*time.Second {
		limit = 30 * time.Second
	}
	call, cancel := context.WithTimeout(api.WithPrivateModelCall(ctx), limit)
	defer cancel()
	vectors, e := client.Embed(call, dispatch.Texts, api.EmbedDocument)
	if e != nil {
		code := "provider_failed"
		if call.Err() != nil {
			code = "cancelled"
		}
		if errors.Is(e, embedding.ErrPrivateEmbeddingOutput) {
			code = "invalid_output"
		}
		return s.failed(ctx, dispatch.Run.ID, code)
	}
	_, current, e := s.selected(ctx, model.ModelID)
	if e != nil || current.Digest != model.Digest {
		return s.failed(ctx, dispatch.Run.ID, "configuration_changed")
	}
	out, e := s.repo.Complete(ctx, dispatch.Run.ID, current.Digest, vectors)
	if e != nil {
		// A lost DB acknowledgement must reconcile the existing run, never send
		// the batch again. Success remains success if it actually committed.
		if reconciled, read := s.failed(ctx, dispatch.Run.ID, "provider_failed"); read == nil {
			return reconciled, nil
		}
	}
	return out, e
}
