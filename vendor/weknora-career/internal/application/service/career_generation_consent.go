package service

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/application/careerrewritemodel"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// All sender configuration is trusted server configuration; zero Config is unavailable.
// Confirm persists a queued run only. A separately registered reconciler may
// enqueue it; there is no inline transport, hidden retry or default model.
type CareerGenerationConsentService struct {
	intents       interfaces.CareerGenerationIntentRepository
	runs          interfaces.CareerGenerationRepository
	models        interfaces.ModelService
	config        careercompositionmodel.Config
	rewriteConfig careerrewritemodel.Config
	now           func() time.Time
}

func NewCareerGenerationConsentService(intents interfaces.CareerGenerationIntentRepository, runs interfaces.CareerGenerationRepository, models interfaces.ModelService, config careercompositionmodel.Config, rewrite ...careerrewritemodel.Config) *CareerGenerationConsentService {
	config.AllowedModelIDs = append([]string(nil), config.AllowedModelIDs...)
	var textConfig careerrewritemodel.Config
	if len(rewrite) == 1 {
		textConfig = rewrite[0]
		textConfig.AllowedModelIDs = append([]string(nil), textConfig.AllowedModelIDs...)
	}
	return &CareerGenerationConsentService{intents: intents, runs: runs, models: models, config: config, rewriteConfig: textConfig, now: func() time.Time { return time.Now().UTC() }}
}
func (s *CareerGenerationConsentService) Issue(ctx context.Context, compositionID string, revision int, modelID, parentRunID string, rewrite ...types.CareerRewriteOptions) (*types.CareerGenerationIntentView, error) {
	if err := compositionIdentity(ctx, compositionID); err != nil {
		return nil, err
	}
	if parentRunID != "" {
		if err := compositionIdentity(ctx, parentRunID); err != nil {
			return nil, err
		}
	}
	if revision < 2 || revision > 50 {
		return nil, types.ErrCareerGenerationInvalid
	}
	if s == nil || s.intents == nil {
		return nil, careercompositionmodel.Unavailable
	}
	options, err := generationRewriteOptions(ctx, rewrite)
	if err != nil {
		return nil, err
	}
	selected, err := s.selectForOperation(ctx, options.Operation, modelID)
	if err != nil {
		return nil, err
	}
	return s.intents.Issue(ctx, types.CareerGenerationIntentIssue{CompositionID: compositionID, BoundaryRevision: revision, ModelID: selected.ModelID, ModelDigest: selected.Digest, Provider: selected.Provider, ModelName: selected.ModelName, Destination: selected.Destination, ParentRunID: parentRunID, Now: s.now(), Operation: options.Operation, RewriteTargetIDs: options.RewriteTargetIDs, BaseApprovedID: options.BaseApprovedID, IncludeRewriteReason: options.IncludeRewriteReason})
}
func generationRewriteOptions(ctx context.Context, values []types.CareerRewriteOptions) (types.CareerRewriteOptions, error) {
	var v types.CareerRewriteOptions
	if len(values) > 1 {
		return v, types.ErrCareerGenerationInvalid
	}
	if len(values) == 1 {
		v = values[0]
	}
	if v.Operation == "" {
		if v.RewriteTargetIDs != nil || v.BaseApprovedID != nil || v.IncludeRewriteReason {
			return v, types.ErrCareerGenerationInvalid
		}
		return v, nil
	}
	if v.Operation != types.CareerGenerationRewrite || len(v.RewriteTargetIDs) < 1 || len(v.RewriteTargetIDs) > 20 {
		return v, types.ErrCareerGenerationInvalid
	}
	seen := map[string]bool{}
	for _, id := range v.RewriteTargetIDs {
		if compositionIdentity(ctx, id) != nil || seen[id] {
			return v, types.ErrCareerGenerationInvalid
		}
		seen[id] = true
	}
	if v.BaseApprovedID != nil && compositionIdentity(ctx, *v.BaseApprovedID) != nil {
		return v, types.ErrCareerGenerationInvalid
	}
	v.RewriteTargetIDs = append([]string(nil), v.RewriteTargetIDs...)
	if v.BaseApprovedID != nil {
		copyID := *v.BaseApprovedID
		v.BaseApprovedID = &copyID
	}
	return v, nil
}
func (s *CareerGenerationConsentService) selectForOperation(ctx context.Context, operation, id string) (*careercompositionmodel.Selection, error) {
	if operation == types.CareerGenerationRewrite {
		return careerrewritemodel.Select(ctx, s.models, s.rewriteConfig, id)
	}
	if operation != "" {
		return nil, types.ErrCareerGenerationInvalid
	}
	return careercompositionmodel.Select(ctx, s.models, s.config, id)
}
func (s *CareerGenerationConsentService) GetIntent(ctx context.Context, id string) (*types.CareerGenerationIntentView, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, err
	}
	if s == nil || s.intents == nil {
		return nil, careercompositionmodel.Unavailable
	}
	return s.intents.Get(ctx, id, s.now())
}
func (s *CareerGenerationConsentService) Confirm(ctx context.Context, id string, approved bool, idempotencyKey string) (*types.CareerGenerationRun, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, err
	}
	if !approved {
		return nil, types.ErrCareerGenerationInvalid
	}
	key, err := careerRequestKey(idempotencyKey)
	if err != nil {
		return nil, err
	}
	if s == nil || s.intents == nil {
		return nil, careercompositionmodel.Unavailable
	}
	view, err := s.intents.Get(ctx, id, s.now())
	if err != nil {
		return nil, err
	}
	if view == nil || view.ID != id {
		return nil, types.ErrCareerNotFound
	}
	// Recovery of consumed rewrite consent cannot require the old deployment or
	// model to remain enabled: this branch only recovers the already bound run.
	if view.Operation == types.CareerGenerationRewrite && view.Consumed {
		return s.intents.Confirm(ctx, types.CareerGenerationIntentConfirm{IntentID: id, RequestKey: key, Approved: true, Now: s.now()})
	}
	selected, err := s.selectForOperation(ctx, view.Operation, view.ModelID)
	if err != nil {
		return nil, err
	}
	// The repository compares current model digest and consumes the exact intent
	// in the same transaction as creating its one durable send-authorized run.
	return s.intents.Confirm(ctx, types.CareerGenerationIntentConfirm{IntentID: id, RequestKey: key, CurrentModelDigest: selected.Digest, Approved: true, Now: s.now()})
}
func (s *CareerGenerationConsentService) GetRun(ctx context.Context, id string) (*types.CareerGenerationRun, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, err
	}
	if s == nil || s.runs == nil {
		return nil, careercompositionmodel.Unavailable
	}
	return s.runs.Get(ctx, id)
}
func (s *CareerGenerationConsentService) Cancel(ctx context.Context, id string) (*types.CareerGenerationRun, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, err
	}
	if s == nil || s.runs == nil {
		return nil, careercompositionmodel.Unavailable
	}
	// This fences local completion. Already delivered remote requests may still
	// incur cost or finish; cancellation does not promise vendor-side retraction.
	return s.runs.Cancel(ctx, id, s.now())
}
