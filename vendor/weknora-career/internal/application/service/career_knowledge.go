package service

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type CareerKnowledgeConfig struct{ Enabled bool }
type careerKnowledgeService struct {
	views       interfaces.CareerKnowledgeRepository
	policies    interfaces.CareerNativePrivateRepository
	index       interfaces.CareerNativeIndexRepository
	maintenance *CareerNativeIndexMaintenance
	config      CareerKnowledgeConfig
	vector      interfaces.CareerVectorQueryService
	answer      interfaces.CareerAnswerReadiness
}

func NewCareerKnowledgeService(v interfaces.CareerKnowledgeRepository, p interfaces.CareerNativePrivateRepository, i interfaces.CareerNativeIndexRepository, w *CareerNativeIndexMaintenance, c CareerKnowledgeConfig, vector interfaces.CareerVectorQueryService, answer ...interfaces.CareerAnswerReadiness) interfaces.CareerKnowledgeService {
	s := &careerKnowledgeService{views: v, policies: p, index: i, maintenance: w, config: c, vector: vector}
	if len(answer) == 1 {
		s.answer = answer[0]
	}
	return s
}

func (s *careerKnowledgeService) Capabilities(ctx context.Context) (*types.CareerKnowledgeCapabilities, error) {
	if _, e := types.CareerScopeFromContext(ctx); e != nil {
		return nil, e
	}
	v, e := s.views.Inspect(ctx)
	if e != nil {
		return nil, e
	}
	if !s.config.Enabled {
		v.Available = false
		v.Keyword = false
		v.Reason = "disabled"
	} else if !s.maintenance.Running() {
		v.Available = false
		v.Keyword = false
		v.Reason = "maintenance_unavailable"
	}
	if s.vector != nil {
		q, read := s.vector.Capabilities(ctx)
		if read != nil && (errors.Is(read, types.ErrCareerUnauthorized) || errors.Is(read, types.ErrCareerForbidden) || errors.Is(read, types.ErrCareerNotFound) || ctx.Err() != nil) {
			return nil, read
		}
		if read == nil && q.Available {
			v.Vector = true
			v.Hybrid = q.Hybrid && v.Keyword
			v.Available = true
			if !v.Keyword {
				v.Reason = "vector_ready"
			}
		}
	}
	// A working direct citation-answer path is distinct from a full research
	// Agent. Readiness never transmits content or replaces per-send consent.
	v.QuestionAnswering = false
	if v.Available && s.answer != nil {
		a, read := s.answer.Inspect(ctx)
		if read != nil && answerScopeError(ctx, read) {
			return nil, read
		}
		v.QuestionAnswering = read == nil && a != nil && a.Available
	}
	return v, nil
}
func (s *careerKnowledgeService) ready(ctx context.Context) error {
	v, e := s.Capabilities(ctx)
	if e != nil {
		return e
	}
	if !v.Available || !v.Keyword {
		return types.ErrCareerNativeIndexUnavailable
	}
	return nil
}
func (s *careerKnowledgeService) Sources(ctx context.Context, limit, offset int) ([]types.CareerKnowledgeSource, int64, error) {
	if _, e := types.CareerScopeFromContext(ctx); e != nil {
		return nil, 0, e
	}
	return s.views.Sources(ctx, limit, offset)
}
func (s *careerKnowledgeService) Source(ctx context.Context, id string) (*types.CareerKnowledgeSource, error) {
	if e := structureIdentity(ctx, id); e != nil {
		return nil, e
	}
	return s.views.Source(ctx, id)
}
func (s *careerKnowledgeService) Publish(ctx context.Context, in types.CareerKnowledgePublish) (*types.CareerKnowledgeSource, error) {
	if e := structureIdentity(ctx, in.DocumentID, in.VersionID); e != nil {
		return nil, e
	}
	if !in.ExplicitConfirm || (in.DocumentKind != "job" && in.DocumentKind != "resume") || (in.DocumentKind == "resume" && in.ExtractionRunID == nil) {
		return nil, types.ErrCareerNativeInvalid
	}
	if in.ExtractionRunID != nil {
		if e := structureIdentity(ctx, *in.ExtractionRunID); e != nil {
			return nil, e
		}
	}
	key, e := careerRequestKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	if e = s.ready(ctx); e != nil {
		return nil, e
	}
	p, e := s.policies.CreatePolicy(ctx, types.CareerNativePolicyCreate{DocumentKind: in.DocumentKind, DocumentID: in.DocumentID, VersionID: in.VersionID, ExtractionRunID: in.ExtractionRunID, RequestKey: key, ExplicitConfirm: true})
	if e != nil {
		return nil, e
	}
	if _, e = s.index.Publish(ctx, types.CareerNativeIndexPublish{PolicyID: p.ID, Generation: p.Generation, ExplicitConfirm: true}); e != nil {
		return nil, e
	}
	// Policy creation may commit before a retriable publication failure. The
	// original key and source identity safely reconcile both steps on retry.
	v, e := s.views.Source(ctx, p.ID)
	if e != nil {
		return nil, e
	}
	if v.Authority != "authorized" || v.IndexState != "published" {
		return nil, types.ErrCareerConflict
	}
	return v, nil
}
func (s *careerKnowledgeService) Revoke(ctx context.Context, id string, generation int64) (*types.CareerKnowledgeSource, error) {
	if e := structureIdentity(ctx, id); e != nil {
		return nil, e
	}
	if generation < 1 || generation > 2 {
		return nil, types.ErrCareerNativeInvalid
	}
	_, e := s.policies.TombstonePolicy(ctx, id, generation)
	if e != nil && !errors.Is(e, types.ErrCareerConflict) {
		return nil, e
	}
	v, read := s.views.Source(ctx, id)
	if read != nil {
		return nil, read
	}
	if v.Status != "tombstoned" || v.Generation != 2 {
		return nil, types.ErrCareerConflict
	}
	// A lost acknowledgement of the one-way 1→2 revocation is safe to replay;
	// an enabled search engine is deliberately not required to revoke access.
	return v, nil
}
func (s *careerKnowledgeService) Search(ctx context.Context, in types.CareerKnowledgeSearch) ([]types.CareerNativeIndexHit, error) {
	if _, e := types.CareerScopeFromContext(ctx); e != nil {
		return nil, e
	}
	if len(in.Selections) < 1 || len(in.Selections) > types.CareerNativePrivateMaxSelection || strings.TrimSpace(in.Query) == "" || len(in.Query) > 4096 || !utf8.ValidString(in.Query) || strings.ContainsRune(in.Query, 0) || in.TopK < 1 || in.TopK > 20 {
		return nil, types.ErrCareerNativeInvalid
	}
	selections := make([]types.CareerNativeSourceSelection, 0, len(in.Selections))
	seen := map[string]bool{}
	for _, v := range in.Selections {
		if e := structureIdentity(ctx, v.PolicyID); e != nil {
			return nil, e
		}
		if v.Generation != 1 || seen[v.PolicyID] {
			return nil, types.ErrCareerNativeInvalid
		}
		seen[v.PolicyID] = true
		selections = append(selections, types.CareerNativeSourceSelection{PolicyID: v.PolicyID, Generation: v.Generation})
	}
	if e := s.ready(ctx); e != nil {
		return nil, e
	}
	return s.index.Search(ctx, types.CareerNativeIndexSearch{Mode: in.Mode, Selections: selections, Query: in.Query, TopK: in.TopK})
}
