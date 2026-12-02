package service

import (
	"context"
	model "github.com/Tencent/WeKnora/internal/application/careerroadmapmodel"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"slices"
	"time"
)

var roadmapGenerationSlots = make(chan struct{}, 8)

type careerRoadmapGenerationService struct {
	repo        interfaces.CareerRoadmapGenerationRepository
	models      interfaces.ModelService
	config      model.Config
	now         func() time.Time
	selectModel func(context.Context, interfaces.ModelService, model.Config, string) (*model.Selection, error)
	generate    func(context.Context, string, types.CareerRoadmapGenerationInput, model.Permit) (*model.Result, error)
}

func NewCareerRoadmapGenerationService(repo interfaces.CareerRoadmapGenerationRepository, models interfaces.ModelService, cfg model.Config) interfaces.CareerRoadmapGenerationService {
	cfg.AllowedModelIDs = append([]string(nil), cfg.AllowedModelIDs...)
	if len(cfg.AllowedModelIDs) == 0 || len(cfg.AllowedModelIDs) > 64 {
		cfg.Enabled = false
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	} else if cfg.Timeout < time.Second || cfg.Timeout > 30*time.Second {
		cfg.Enabled = false
		cfg.Timeout = 30 * time.Second
	}
	return &careerRoadmapGenerationService{repo: repo, models: models, config: cfg, now: func() time.Time { return time.Now().UTC() }, selectModel: model.Select, generate: model.New(models, cfg).Generate}
}
func (s *careerRoadmapGenerationService) authorize(ctx context.Context, ids ...string) error {
	if e := compositionIdentity(ctx, ids...); e != nil {
		return e
	}
	if s.repo == nil {
		return model.Unavailable
	}
	return s.repo.Authorize(ctx)
}
func (s *careerRoadmapGenerationService) Capabilities(ctx context.Context) (*types.CareerRoadmapGenerationCapabilities, error) {
	if e := s.authorize(ctx); e != nil {
		return nil, e
	}
	out := &types.CareerRoadmapGenerationCapabilities{Reason: "disabled", Models: []types.CareerInterviewModelChoice{}}
	if !s.config.Enabled {
		return out, nil
	}
	out.Reason = "no_available_models"
	seen := map[string]bool{}
	for _, id := range s.config.AllowedModelIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		v, e := s.selectModel(ctx, s.models, s.config, id)
		if e != nil || v == nil {
			continue
		}
		out.Models = append(out.Models, types.CareerInterviewModelChoice{ID: v.ModelID, Provider: v.Provider, ModelName: v.ModelName, Destination: v.Destination})
	}
	out.Available = len(out.Models) > 0
	if out.Available {
		out.Reason = ""
	}
	return out, nil
}
func rgIntentView(r *types.CareerRoadmapGenerationRecord) *types.CareerRoadmapGenerationIntent {
	var runID *string
	if r.ConsumedAt != nil {
		v := r.ID
		runID = &v
	}
	messages := r.Messages
	if r.Status == "failed" || r.Status == "cancelled" || r.Status == "unknown" {
		messages = []types.CareerRoadmapGenerationMessage{}
	}
	return &types.CareerRoadmapGenerationIntent{ID: r.ID, RoadmapID: r.RoadmapID, BaseRevision: r.BaseRevision, ModelID: r.ModelID, Provider: r.Provider, ModelName: r.ModelName, Destination: r.Destination, Messages: messages, ExpiresAt: r.ExpiresAt, Consumed: r.ConsumedAt != nil, RunID: runID, DeliveryWarning: r.DeliveryWarning || r.DeliveryUnknown, AdjustmentTaskIDs: slices.Clone(r.Input.AdjustmentTaskIDs)}
}
func rgRunView(r *types.CareerRoadmapGenerationRecord) *types.CareerRoadmapGenerationRun {
	return &types.CareerRoadmapGenerationRun{ID: r.ID, IntentID: r.ID, RoadmapID: r.RoadmapID, BaseRevision: r.BaseRevision, Status: r.Status, SafeCode: r.SafeCode, DeliveryUnknown: r.DeliveryUnknown, DeadlineAt: r.DeadlineAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, AdjustmentTaskIDs: slices.Clone(r.Input.AdjustmentTaskIDs)}
}
func (s *careerRoadmapGenerationService) IssueIntent(ctx context.Context, id string, in types.CareerRoadmapGenerationIntentWrite) (*types.CareerRoadmapGenerationIntent, error) {
	if e := s.authorize(ctx, id); e != nil {
		return nil, e
	}
	if in.ExpectedRevision < 1 || !interviewModelID(in.ModelID) || !types.CareerRoadmapAdjustmentIDsValid(in.AdjustmentTaskIDs) {
		return nil, types.ErrCareerRoadmapInvalid
	}
	adjustmentTaskIDs := slices.Clone(in.AdjustmentTaskIDs)
	v, e := s.selectModel(ctx, s.models, s.config, in.ModelID)
	if e != nil {
		return nil, e
	}
	if v == nil {
		return nil, model.Unavailable
	}
	row, e := s.repo.IssueIntent(ctx, types.CareerRoadmapGenerationIssue{RoadmapID: id, ExpectedRevision: in.ExpectedRevision, ModelID: v.ModelID, ModelDigest: v.Digest, Provider: v.Provider, ModelName: v.ModelName, Destination: v.Destination, Now: s.now(), AdjustmentTaskIDs: adjustmentTaskIDs})
	if e != nil {
		return nil, e
	}
	return rgIntentView(row), nil
}
func (s *careerRoadmapGenerationService) GetIntent(ctx context.Context, id string) (*types.CareerRoadmapGenerationIntent, error) {
	if e := s.authorize(ctx, id); e != nil {
		return nil, e
	}
	row, e := s.repo.Get(ctx, id, s.now())
	if e != nil {
		return nil, e
	}
	return rgIntentView(row), nil
}
func (s *careerRoadmapGenerationService) ConfirmIntent(ctx context.Context, id string, in types.CareerRoadmapGenerationConfirmWrite) (*types.CareerRoadmapGenerationRun, error) {
	if e := s.authorize(ctx, id); e != nil {
		return nil, e
	}
	if !in.ApproveConfirmed {
		return nil, types.ErrCareerRoadmapInvalid
	}
	key, e := roadmapKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	existing, e := s.repo.Get(ctx, id, s.now())
	if e != nil {
		return nil, e
	}
	// Recovery is read-only even when the configured model has since been removed.
	if existing.ConsumedAt != nil {
		row, _, e := s.repo.Confirm(ctx, types.CareerRoadmapGenerationConfirm{IntentID: id, RequestKey: key, ModelDigest: existing.ModelDigest, Now: s.now(), Timeout: s.config.Timeout})
		if e != nil {
			return nil, e
		}
		return rgRunView(row), nil
	}
	v, e := s.selectModel(ctx, s.models, s.config, existing.ModelID)
	if e != nil {
		return nil, e
	}
	if v == nil {
		return nil, model.Unavailable
	}
	if v.Digest != existing.ModelDigest || v.Provider != existing.Provider || v.ModelName != existing.ModelName || v.Destination != existing.Destination {
		return nil, types.ErrCareerConflict
	}
	select {
	case roadmapGenerationSlots <- struct{}{}:
		defer func() { <-roadmapGenerationSlots }()
	default:
		return nil, types.ErrCareerRoadmapLimit
	}
	row, fresh, e := s.repo.Confirm(ctx, types.CareerRoadmapGenerationConfirm{IntentID: id, RequestKey: key, ModelDigest: v.Digest, Now: s.now(), Timeout: s.config.Timeout})
	if e != nil {
		return nil, e
	}
	if !fresh {
		return rgRunView(row), nil
	}
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, e
	}
	fence := func(c context.Context) (bool, error) { return s.repo.Continue(c, row.ID, s.now()) }
	permit := model.TrustedPermit(scope, row.ModelID, row.Input, model.Binding{IntentID: row.ID, RunID: row.ID, RoadmapID: row.RoadmapID, BaseRevision: row.BaseRevision, ModelDigest: row.ModelDigest, PayloadDigest: row.PayloadDigest, ProtocolDigest: row.ProtocolDigest, DeadlineAt: *row.DeadlineAt}, fence)
	result, sendErr := s.generate(ctx, row.ModelID, row.Input, permit)
	var proposal *types.CareerRoadmapPlanContent
	code := "model_failed"
	if sendErr == nil && result != nil {
		proposal = result.Proposal
	} else if sendErr != nil {
		switch sendErr {
		case model.InvalidOutput, model.Timeout, model.Canceled, model.Forbidden, model.Unavailable, model.ProviderFailure:
			code = sendErr.Error()
		}
	}
	// Persist uncertainty even after caller cancellation; no resend or detached model call.
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	final, e := s.repo.Complete(finishCtx, row.ID, proposal, code, s.now())
	if e != nil {
		return nil, e
	}
	return rgRunView(final), nil
}
func (s *careerRoadmapGenerationService) GetRun(ctx context.Context, id string) (*types.CareerRoadmapGenerationRun, error) {
	if e := s.authorize(ctx, id); e != nil {
		return nil, e
	}
	r, e := s.repo.Get(ctx, id, s.now())
	if e != nil {
		return nil, e
	}
	if r.ConsumedAt == nil {
		return nil, types.ErrCareerNotFound
	}
	return rgRunView(r), nil
}
func (s *careerRoadmapGenerationService) Output(ctx context.Context, id string) (*types.CareerRoadmapGenerationOutput, error) {
	if e := s.authorize(ctx, id); e != nil {
		return nil, e
	}
	r, e := s.repo.Get(ctx, id, s.now())
	if e != nil {
		return nil, e
	}
	if r.Status != "succeeded" || r.Proposal == nil {
		return nil, types.ErrCareerConflict
	}
	return &types.CareerRoadmapGenerationOutput{RunID: r.ID, RoadmapID: r.RoadmapID, BaseRevision: r.BaseRevision, Proposal: *r.Proposal, AdjustmentTaskIDs: slices.Clone(r.Input.AdjustmentTaskIDs)}, nil
}
func (s *careerRoadmapGenerationService) CancelRun(ctx context.Context, id string) (*types.CareerRoadmapGenerationRun, error) {
	if e := s.authorize(ctx, id); e != nil {
		return nil, e
	}
	r, e := s.repo.Cancel(ctx, id, s.now())
	if e != nil {
		return nil, e
	}
	return rgRunView(r), nil
}
