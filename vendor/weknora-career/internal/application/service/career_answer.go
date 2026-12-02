package service

import (
	"context"
	"errors"
	"maps"
	"time"

	model "github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeranswer"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type CareerAnswerService struct {
	repo      interfaces.CareerAnswerRepository
	readiness *CareerAnswerReadiness
	keyword   interfaces.CareerKnowledgeService
	vector    interfaces.CareerVectorQueryService
	generator *model.Generator
	rates     map[string]types.CareerAnswerUnitRate
}

func NewCareerAnswerService(r interfaces.CareerAnswerRepository, m *CareerPrivateModels, k interfaces.CareerKnowledgeService, v interfaces.CareerVectorQueryService, c model.Config) *CareerAnswerService {
	c.AllowedModelIDs = append([]string(nil), c.AllowedModelIDs...)
	return &CareerAnswerService{repo: r, readiness: NewCareerAnswerReadiness(r, m, c), keyword: k, vector: v,
		generator: model.New(m, c), rates: maps.Clone(c.EstimateRates)}
}

func (s *CareerAnswerService) answerRate(id string) *types.CareerAnswerUnitRate {
	if rate, ok := s.rates[id]; ok && rate.Valid() {
		return &rate
	}
	return nil
}
func (s *CareerAnswerService) selected(ctx context.Context, id string) (*careermodelsnapshot.Disclosure, string, error) {
	return s.readiness.selected(ctx, id)
}
func (s *CareerAnswerService) Capabilities(ctx context.Context) (*types.CareerAnswerCapabilities, error) {
	out, e := s.readiness.Inspect(ctx)
	if e != nil || !out.Available {
		return out, e
	}
	ready := false
	if s.keyword != nil {
		v, e := s.keyword.Capabilities(ctx)
		if e == nil {
			ready = v.Keyword
		} else if answerScopeError(ctx, e) {
			return nil, e
		}
	}
	if s.vector != nil {
		v, e := s.vector.Capabilities(ctx)
		if e == nil {
			ready = ready || v.Available
		} else if answerScopeError(ctx, e) {
			return nil, e
		}
	}
	if !ready {
		out.Available = false
		out.Reason = "retrieval_unavailable"
	}
	return out, nil
}
func answerScopeError(ctx context.Context, e error) bool {
	return ctx.Err() != nil || errors.Is(e, types.ErrCareerUnauthorized) || errors.Is(e, types.ErrCareerForbidden) || errors.Is(e, types.ErrCareerNotFound)
}
func (s *CareerAnswerService) evidence(ctx context.Context, in types.CareerAnswerIssue) ([]types.CareerNativeIndexHit, error) {
	if in.Mode == "keyword" {
		if in.QueryID != "" || s.keyword == nil {
			return nil, types.ErrCareerNativeInvalid
		}
		return s.keyword.Search(ctx, types.CareerKnowledgeSearch{Selections: in.Selections, Query: in.Question, TopK: 10})
	}
	if in.Mode != "vector" && in.Mode != "hybrid" || len(in.Selections) != 0 || s.vector == nil {
		return nil, types.ErrCareerNativeInvalid
	}
	if e := structureIdentity(ctx, in.QueryID); e != nil {
		return nil, e
	}
	r, e := s.vector.Result(ctx, in.QueryID)
	if e != nil {
		return nil, e
	}
	if !r.Available || r.Query.Mode != in.Mode || r.Query.Query != in.Question {
		return nil, types.ErrCareerConflict
	}
	if len(r.Hits) > careeranswer.MaxCandidates {
		return nil, types.ErrCareerNativeInvalid
	}
	out := make([]types.CareerNativeIndexHit, 0, len(r.Hits))
	for _, h := range r.Hits {
		out = append(out, h.Citation)
	}
	return out, nil
}
func (s *CareerAnswerService) Issue(ctx context.Context, in types.CareerAnswerIssue) (*types.CareerAnswerView, error) {
	if _, e := types.CareerScopeFromContext(ctx); e != nil {
		return nil, e
	}
	if _, e := careeranswer.Prepare(in.Question, []types.CareerNativeIndexHit{}); e != nil {
		return nil, types.ErrCareerNativeInvalid
	}
	d, binding, e := s.selected(ctx, in.ModelID)
	if e != nil {
		return nil, e
	}
	hits, e := s.evidence(ctx, in)
	if e != nil {
		return nil, e
	}
	var query *string
	if in.QueryID != "" {
		query = &in.QueryID
	}
	return s.repo.Issue(ctx, types.CareerAnswerPrepare{Question: in.Question, Mode: in.Mode, QueryID: query, ModelID: in.ModelID, ModelDigest: d.Digest, CredentialBinding: binding, Provider: d.Provider, ModelName: d.ModelName, Destination: d.Destination, Hits: hits, RateQuote: s.answerRate(in.ModelID)})
}
func (s *CareerAnswerService) View(ctx context.Context, id string) (*types.CareerAnswerView, error) {
	if e := structureIdentity(ctx, id); e != nil {
		return nil, e
	}
	return s.repo.View(ctx, id)
}
func (s *CareerAnswerService) Recent(ctx context.Context) ([]types.CareerAnswerView, error) {
	if _, e := types.CareerScopeFromContext(ctx); e != nil {
		return nil, e
	}
	return s.repo.Recent(ctx)
}
func (s *CareerAnswerService) Cancel(ctx context.Context, id string) (*types.CareerAnswerView, error) {
	if e := structureIdentity(ctx, id); e != nil {
		return nil, e
	}
	return s.repo.Cancel(ctx, id)
}
func (s *CareerAnswerService) Delete(ctx context.Context, id string) error {
	if e := structureIdentity(ctx, id); e != nil {
		return e
	}
	return s.repo.Delete(ctx, id)
}

func (s *CareerAnswerService) failed(ctx context.Context, id, code string) (*types.CareerAnswerView, error) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if e := s.repo.Fail(cleanup, id, code); e != nil {
		return nil, e
	}
	return s.repo.View(cleanup, id)
}
func (s *CareerAnswerService) invalidOutput(ctx context.Context, binding types.CareerAnswerBinding, usage *types.CareerAnswerTokenCounts) (*types.CareerAnswerView, error) {
	if usage == nil {
		return s.failed(ctx, binding.RunID, "invalid_output")
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.repo.FailInvalidOutput(cleanup, binding, usage); err != nil {
		return s.failed(ctx, binding.RunID, "configuration_changed")
	}
	return s.repo.View(cleanup, binding.RunID)
}
func (s *CareerAnswerService) generate(ctx context.Context, id string, p *careeranswer.Prepared, permit model.Permit) (out *model.Result, err error) {
	defer func() {
		if recover() != nil {
			out = nil
			err = model.ProviderFailure
		}
	}()
	return s.generator.Generate(ctx, id, p, permit)
}
func (s *CareerAnswerService) watch(ctx context.Context, b types.CareerAnswerBinding, cancel context.CancelFunc, done chan<- struct{}) {
	watchCareerSend(ctx, func(check context.Context) error { return s.repo.Continue(check, b) }, cancel, done)
}
func (s *CareerAnswerService) Send(ctx context.Context, id string, approved bool, key string) (*types.CareerAnswerView, error) {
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
		return v, nil
	}
	selected, _, e := s.selected(ctx, v.ModelID)
	if e != nil {
		return nil, e
	}
	d, e := s.repo.Consume(ctx, id, selected.Digest, key)
	if e != nil {
		return nil, e
	}
	if d.Replayed {
		return d.View, nil
	}
	var p *careeranswer.Prepared
	if d.View.Mode == "evaluation" {
		p, e = careeranswer.PrepareMemory(d.View.Question, d.View.MemoryEvidence)
	} else {
		p, e = careeranswer.Prepare(d.View.Question, d.View.Evidence)
	}
	if e != nil {
		return s.failed(ctx, id, "configuration_changed")
	}
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return s.failed(ctx, id, "configuration_changed")
	}
	call, cancel := context.WithTimeout(api.WithPrivateModelCall(ctx), 30*time.Second)
	permit := model.TrustedPermit(scope, d.View.ModelID, p, d.Binding, func(check context.Context, b model.Binding) error { return s.repo.Continue(check, b) })
	done := make(chan struct{})
	go s.watch(call, d.Binding, cancel, done)
	result, e := s.generate(call, d.View.ModelID, p, permit)
	cancel()
	<-done
	if e != nil {
		code := "provider_failed"
		if errors.Is(e, model.InvalidOutput) {
			return s.invalidOutput(ctx, d.Binding, result.TokenCounts())
		} else if errors.Is(e, model.Forbidden) || errors.Is(e, model.Unavailable) {
			code = "configuration_changed"
		} else if errors.Is(e, model.Timeout) || errors.Is(e, model.Canceled) {
			code = "cancelled"
		}
		return s.failed(ctx, id, code)
	}
	if result == nil {
		return s.failed(ctx, id, "provider_failed")
	}
	if e = s.repo.Complete(ctx, d.Binding, result.CopyRawOutput(), result.TokenCounts()); e != nil {
		return s.failed(ctx, id, "configuration_changed")
	}
	return s.repo.View(ctx, id)
}
