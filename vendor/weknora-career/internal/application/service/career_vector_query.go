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

type careerVectorQueryService struct {
	repo        interfaces.CareerVectorQueryRepository
	models      *CareerPrivateModels
	publisher   interfaces.CareerEmbeddingService
	config      CareerEmbeddingConfig
	keyword     CareerKnowledgeConfig
	maintenance *CareerNativeIndexMaintenance
}

func NewCareerVectorQueryService(r interfaces.CareerVectorQueryRepository, m *CareerPrivateModels, p interfaces.CareerEmbeddingService, c CareerEmbeddingConfig, k CareerKnowledgeConfig, w *CareerNativeIndexMaintenance) interfaces.CareerVectorQueryService {
	c.AllowedModelIDs = append([]string(nil), c.AllowedModelIDs...)
	return &careerVectorQueryService{r, m, p, c, k, w}
}
func (s *careerVectorQueryService) hybridReady() bool {
	return s.keyword.Enabled && s.maintenance.Running()
}
func (s *careerVectorQueryService) Capabilities(ctx context.Context) (*types.CareerVectorQueryCapabilities, error) {
	p, e := s.publisher.Capabilities(ctx)
	if e != nil {
		return nil, e
	}
	out := &types.CareerVectorQueryCapabilities{Reason: p.Reason, Models: p.Models}
	if !p.Available {
		return out, nil
	}
	if e = s.repo.Available(ctx); e != nil {
		if !errors.Is(e, types.ErrCareerNativeIndexUnavailable) {
			return nil, e
		}
		out.Reason = "query_storage_unavailable"
		return out, nil
	}
	out.Available = true
	out.Hybrid = s.hybridReady()
	out.Reason = "ready"
	return out, nil
}
func (s *careerVectorQueryService) Issue(ctx context.Context, in types.CareerVectorQueryIssue) (*types.CareerVectorQueryView, error) {
	if in.Mode == "hybrid" && !s.hybridReady() {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	f, v, e := privateEmbeddingSelection(ctx, s.models, s.config, in.ModelID)
	if e != nil {
		return nil, e
	}
	b, e := f.CredentialBinding()
	if e != nil {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	return s.repo.Issue(ctx, types.CareerVectorQueryPrepare{CareerVectorQueryIssue: in, ModelDigest: v.Digest, CredentialBinding: b, Provider: v.Provider, ModelName: v.ModelName, Destination: v.Destination, Dimensions: v.Dimensions, MaxInputRunes: v.MaxInputRunes})
}
func (s *careerVectorQueryService) View(ctx context.Context, id string) (*types.CareerVectorQueryView, error) {
	if e := structureIdentity(ctx, id); e != nil {
		return nil, e
	}
	return s.repo.View(ctx, id)
}
func (s *careerVectorQueryService) Recent(ctx context.Context) ([]types.CareerVectorQueryView, error) {
	if _, e := types.CareerScopeFromContext(ctx); e != nil {
		return nil, e
	}
	return s.repo.Recent(ctx)
}
func (s *careerVectorQueryService) Result(ctx context.Context, id string) (*types.CareerVectorQueryResult, error) {
	v, e := s.View(ctx, id)
	if e != nil {
		return nil, e
	}
	_, m, e := privateEmbeddingSelection(ctx, s.models, s.config, v.ModelID)
	if e != nil || v.Mode == "hybrid" && !s.hybridReady() {
		v, e = s.repo.View(ctx, id)
		if e != nil {
			return nil, e
		}
		reason := "model_unavailable"
		if v.Mode == "hybrid" && !s.hybridReady() {
			reason = "keyword_unavailable"
		}
		return &types.CareerVectorQueryResult{Query: *v, Reason: reason, CandidateLimit: 20, Hits: []types.CareerVectorHit{}}, nil
	}
	return s.repo.Result(ctx, id, m.Digest)
}
func (s *careerVectorQueryService) failed(ctx context.Context, id, code string) (*types.CareerVectorQueryResult, error) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if e := s.repo.Fail(cleanup, id, code); e != nil {
		return nil, e
	}
	return s.Result(cleanup, id)
}
func (s *careerVectorQueryService) Send(ctx context.Context, id string, approved bool, key string) (*types.CareerVectorQueryResult, error) {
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
	v, e := s.repo.View(ctx, id)
	if e != nil {
		return nil, e
	}
	if v.Status != "awaiting_consent" {
		return s.Result(ctx, id)
	}
	if v.Mode == "hybrid" && !s.hybridReady() {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	f, model, e := privateEmbeddingSelection(ctx, s.models, s.config, v.ModelID)
	if e != nil {
		return nil, e
	}
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, e
	}
	client, e := f.NewClient(scope, v.ModelID)
	if e != nil {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	d, e := s.repo.Consume(ctx, id, model.Digest, key)
	if e != nil {
		return nil, e
	}
	if d.Replayed {
		return s.Result(ctx, id)
	}
	limit := s.config.Timeout
	if limit <= 0 || limit > 30*time.Second {
		limit = 30 * time.Second
	}
	call, cancel := context.WithTimeout(api.WithPrivateModelCall(ctx), limit)
	defer cancel()
	vectors, e := client.Embed(call, []string{d.Text}, api.EmbedQuery)
	if e != nil {
		code := "provider_failed"
		if call.Err() != nil {
			code = "cancelled"
		}
		if errors.Is(e, embedding.ErrPrivateEmbeddingOutput) {
			code = "invalid_output"
		}
		return s.failed(ctx, id, code)
	}
	_, current, e := privateEmbeddingSelection(ctx, s.models, s.config, v.ModelID)
	if e != nil || current.Digest != model.Digest {
		return s.failed(ctx, id, "configuration_changed")
	}
	if e = s.repo.Complete(ctx, id, current.Digest, vectors[0]); e != nil {
		if out, read := s.failed(ctx, id, "provider_failed"); read == nil {
			return out, nil
		}
		return nil, e
	}
	return s.Result(ctx, id)
}
func (s *careerVectorQueryService) Progress(ctx context.Context, policy, model string) (*types.CareerEmbeddingProgress, error) {
	if e := structureIdentity(ctx, policy); e != nil {
		return nil, e
	}
	_, m, e := privateEmbeddingSelection(ctx, s.models, s.config, model)
	if e != nil {
		return s.repo.Progress(ctx, policy, model, "", 20)
	}
	return s.repo.Progress(ctx, policy, model, m.Digest, m.MaxBatchSize)
}
