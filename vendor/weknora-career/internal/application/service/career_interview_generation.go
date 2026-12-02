package service

import (
	"context"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type careerInterviewGenerationService struct {
	ready       func() bool
	runs        interfaces.CareerInterviewGenerationRepository
	sessions    interfaces.CareerInterviewRepository
	members     interfaces.CareerRepository
	models      interfaces.ModelService
	config      careerinterviewmodel.Config
	now         func() time.Time
	selectModel func(context.Context, interfaces.ModelService, careerinterviewmodel.Config, string) (*careerinterviewmodel.Selection, error)
}

func NewCareerInterviewGenerationService(runs interfaces.CareerInterviewGenerationRepository, sessions interfaces.CareerInterviewRepository, members interfaces.CareerRepository, models interfaces.ModelService, config careerinterviewmodel.Config) interfaces.CareerInterviewGenerationService {
	return NewCareerInterviewGenerationServiceWithReadiness(runs, sessions, members, models, config, nil)
}

// Readiness is a trusted in-memory callback, never caller input. Omission fails closed.
func NewCareerInterviewGenerationServiceWithReadiness(runs interfaces.CareerInterviewGenerationRepository, sessions interfaces.CareerInterviewRepository, members interfaces.CareerRepository, models interfaces.ModelService, config careerinterviewmodel.Config, ready func() bool) interfaces.CareerInterviewGenerationService {
	if ready == nil {
		ready = func() bool { return false }
	}
	config.AllowedModelIDs = append([]string(nil), config.AllowedModelIDs...)
	if len(config.AllowedModelIDs) == 0 || len(config.AllowedModelIDs) > 64 {
		config.Enabled = false
	}
	for _, id := range config.AllowedModelIDs {
		if !interviewModelID(id) {
			config.Enabled = false
		}
	}
	return &careerInterviewGenerationService{ready: ready, runs: runs, sessions: sessions, members: members, models: models, config: config, now: func() time.Time { return time.Now().UTC() }, selectModel: careerinterviewmodel.Select}
}
func interviewModelID(id string) bool {
	return types.InterviewTextValid(id, 256, false) && strings.TrimSpace(id) == id
}
func interviewGenerationOperation(op string) bool {
	return op == types.CareerInterviewQuestionOperation || op == types.CareerInterviewFollowupOperation || op == types.CareerInterviewReviewOperation
}
func (s *careerInterviewGenerationService) Capabilities(ctx context.Context) (*types.CareerInterviewGenerationCapabilities, error) {
	if err := compositionIdentity(ctx); err != nil {
		return nil, err
	}
	if s == nil || s.members == nil {
		return nil, careerinterviewmodel.Unavailable
	}
	// Even disabled capability reads verify CURRENT active private membership.
	if _, err := s.members.GetProfile(ctx); err != nil {
		return nil, err
	}
	out := &types.CareerInterviewGenerationCapabilities{Reason: "disabled", Models: []types.CareerInterviewModelChoice{}}
	if !s.config.Enabled {
		return out, nil
	}
	if probe, ok := s.runs.(interface{ MemoryContextAvailable() bool }); ok && !probe.MemoryContextAvailable() {
		out.Reason = "memory_context_unavailable"
		return out, nil
	}
	if !s.ready() {
		out.Reason = "dispatcher_unavailable"
		return out, nil
	}
	if s.models == nil {
		out.Reason = "unavailable"
		return out, nil
	}
	seen := map[string]bool{}
	for _, id := range s.config.AllowedModelIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		selected, err := s.selectModel(ctx, s.models, s.config, id)
		if err != nil || selected == nil || selected.ModelID != id {
			continue
		}
		out.Models = append(out.Models, types.CareerInterviewModelChoice{ID: selected.ModelID, Provider: selected.Provider, ModelName: selected.ModelName, Destination: selected.Destination})
	}
	out.Available = len(out.Models) > 0
	out.Reason = "no_available_models"
	if out.Available {
		out.Reason = ""
	}
	return out, nil
}
func (s *careerInterviewGenerationService) Issue(ctx context.Context, id string, in types.CareerInterviewIntentWrite) (*types.CareerInterviewIntentView, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, err
	}
	if in.ExpectedRevision < 1 || !interviewGenerationOperation(in.Operation) || !interviewModelID(in.ModelID) {
		return nil, types.ErrCareerInterviewInvalid
	}
	if len(in.SelectedMemories) > types.CareerMemoryContextMaxSelected || (in.Operation == types.CareerInterviewReviewOperation && len(in.SelectedMemories) > 0) {
		return nil, types.ErrCareerInterviewInvalid
	}
	seenMemory := map[string]bool{}
	for _, pin := range in.SelectedMemories {
		if compositionIdentity(ctx, pin.MemoryID) != nil || pin.ExpectedRevision < 2 || pin.ExpectedRevision > types.CareerMemoryMaxRevisions || seenMemory[pin.MemoryID] {
			return nil, types.ErrCareerInterviewInvalid
		}
		if pin.Recall != nil && (compositionIdentity(ctx, pin.Recall.QueryID, pin.Recall.ProjectionID) != nil) {
			return nil, types.ErrCareerInterviewInvalid
		}
		seenMemory[pin.MemoryID] = true
	}
	if s == nil || s.runs == nil || s.sessions == nil {
		return nil, careerinterviewmodel.Unavailable
	}
	if probe, ok := s.runs.(interface{ MemoryContextAvailable() bool }); ok && !probe.MemoryContextAvailable() {
		return nil, types.ErrCareerMemoryContextUnavailable
	}
	view, err := s.sessions.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if view == nil || view.Session.ID != id {
		return nil, types.ErrCareerNotFound
	}
	if view.Session.Revision != in.ExpectedRevision {
		return nil, types.ErrCareerConflict
	}
	if !s.config.Enabled || !s.ready() {
		return nil, careerinterviewmodel.Unavailable
	}
	selected, err := s.selectModel(ctx, s.models, s.config, in.ModelID)
	if err != nil {
		return nil, err
	}
	if selected == nil || selected.ModelID != in.ModelID {
		return nil, careerinterviewmodel.Unavailable
	}
	protocol, err := careerinterviewmodel.PromptDigest(view.Session.Mode, in.Operation)
	if err != nil {
		return nil, types.ErrCareerInterviewInvalid
	}
	return s.runs.IssueIntent(ctx, types.CareerInterviewIntentIssue{SelectedMemories: in.SelectedMemories, SessionID: id, Operation: in.Operation, ExpectedRevision: in.ExpectedRevision, ModelID: selected.ModelID, ModelDigest: selected.Digest, ProtocolDigest: protocol, Provider: selected.Provider, ModelName: selected.ModelName, Destination: selected.Destination, Now: s.now()})
}
func (s *careerInterviewGenerationService) GetIntent(ctx context.Context, id string) (*types.CareerInterviewIntentView, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, err
	}
	if s == nil || s.runs == nil {
		return nil, careerinterviewmodel.Unavailable
	}
	return s.runs.GetIntent(ctx, id)
}
func (s *careerInterviewGenerationService) Confirm(ctx context.Context, id string, in types.CareerInterviewIntentConfirmWrite) (*types.CareerInterviewRunRecord, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, err
	}
	if !in.ApproveConfirmed {
		return nil, types.ErrCareerInterviewInvalid
	}
	key, err := interviewPublicKey(in.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	if s == nil || s.runs == nil {
		return nil, careerinterviewmodel.Unavailable
	}
	view, err := s.runs.GetIntent(ctx, id)
	if err != nil {
		return nil, err
	}
	if view == nil || view.ID != id {
		return nil, types.ErrCareerNotFound
	}
	cmd := types.CareerInterviewIntentConfirm{IntentID: id, RequestKey: key, Approved: true, Now: s.now()}
	if !view.Consumed {
		if !s.config.Enabled || !s.ready() {
			return nil, careerinterviewmodel.Unavailable
		}
		// Repository rechecks membership, exact session/head/epoch and both fingerprints
		// atomically. No caller-supplied fingerprint/parent/nonce can replace those checks.
		selected, err := s.selectModel(ctx, s.models, s.config, view.ModelID)
		if err != nil {
			return nil, err
		}
		if selected == nil || selected.ModelID != view.ModelID {
			return nil, careerinterviewmodel.Unavailable
		}
		protocol, err := careerinterviewmodel.ProtocolDigest(view.ModelInput)
		if err != nil {
			return nil, types.ErrCareerInterviewInvalid
		}
		cmd.CurrentModelDigest = selected.Digest
		cmd.CurrentProtocolDigest = protocol
	}
	// Consumed same-key replay may recover while configuration is disabled. Empty
	// current digests are allowed ONLY by repository's already-consumed receipt path;
	// a different key or invalid owner/member/source never creates another run.
	return s.runs.ConfirmIntent(ctx, cmd)
}
func (s *careerInterviewGenerationService) GetRun(ctx context.Context, id string) (*types.CareerInterviewRunRecord, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, err
	}
	if s == nil || s.runs == nil {
		return nil, careerinterviewmodel.Unavailable
	}
	return s.runs.GetRun(ctx, id)
}
func (s *careerInterviewGenerationService) GetRunByIntent(ctx context.Context, sessionID, intentID string) (*types.CareerInterviewRunRecord, error) {
	if err := compositionIdentity(ctx, sessionID, intentID); err != nil {
		return nil, err
	}
	if s == nil || s.runs == nil {
		return nil, careerinterviewmodel.Unavailable
	}
	return s.runs.GetRunByIntent(ctx, sessionID, intentID)
}
func (s *careerInterviewGenerationService) ListRuns(ctx context.Context, id string, limit, offset int) ([]types.CareerInterviewRunRecord, int64, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, 0, err
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return nil, 0, types.ErrCareerInterviewInvalid
	}
	if s == nil || s.runs == nil {
		return nil, 0, careerinterviewmodel.Unavailable
	}
	return s.runs.ListRuns(ctx, id, limit, offset)
}
func (s *careerInterviewGenerationService) Output(ctx context.Context, id string) (*types.CareerInterviewGenerationOutput, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, err
	}
	if s == nil || s.runs == nil {
		return nil, careerinterviewmodel.Unavailable
	}
	return s.runs.Output(ctx, id)
}
func (s *careerInterviewGenerationService) Cancel(ctx context.Context, id string) (*types.CareerInterviewRunRecord, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, err
	}
	if s == nil || s.runs == nil {
		return nil, careerinterviewmodel.Unavailable
	}
	return s.runs.CancelRun(ctx, id, s.now())
}

func (s *careerInterviewGenerationService) ListContextRuns(ctx context.Context, id string, limit, offset int) ([]types.CareerInterviewRunHistoryItem, int64, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, 0, e
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return nil, 0, types.ErrCareerInterviewInvalid
	}
	if s == nil || s.runs == nil {
		return nil, 0, careerinterviewmodel.Unavailable
	}
	history, ok := s.runs.(interfaces.CareerInterviewContextHistoryRepository)
	if !ok {
		return nil, 0, careerinterviewmodel.Unavailable
	}
	return history.ListContextRuns(ctx, id, limit, offset)
}
