package service

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	model "github.com/Tencent/WeKnora/internal/application/careeragentmodel"
	answer "github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeragent"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeranswer"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerjson"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type CareerAgentService struct {
	repo      interfaces.CareerAgentRepository
	readiness *CareerAnswerReadiness
	knowledge interfaces.CareerKnowledgeService
	tools     *CareerAgentTools
	generator *model.Generator
}

func NewCareerAgentService(r interfaces.CareerAgentRepository, m *CareerPrivateModels, k interfaces.CareerKnowledgeService, t *CareerAgentTools, c model.Config) *CareerAgentService {
	c.AllowedModelIDs = append([]string(nil), c.AllowedModelIDs...)
	readiness := answer.Config{Enabled: c.Enabled, AllowedModelIDs: c.AllowedModelIDs, Timeout: c.Timeout}
	return &CareerAgentService{repo: r, readiness: NewCareerAnswerReadiness(r, m, readiness), knowledge: k, tools: t, generator: model.New(m, c)}
}
func (s *CareerAgentService) bindTools(ctx context.Context, selections []types.CareerKnowledgeSearchSelection, queries []string) (*CareerPrivateToolSet, error) {
	if s.tools == nil {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	set, e := s.tools.Bind(ctx, selections, queries)
	if errors.Is(e, ErrCareerAgentTool) {
		return nil, types.ErrCareerConflict
	}
	return set, e
}
func (s *CareerAgentService) Capabilities(ctx context.Context) (*types.CareerAgentCapabilities, error) {
	v, e := s.readiness.Inspect(ctx)
	if e != nil {
		return nil, e
	}
	out := &types.CareerAgentCapabilities{Available: v.Available, Reason: v.Reason, Models: v.Models, MaxSteps: careeragent.MaxSteps}
	if !out.Available {
		return out, nil
	}
	if s.tools == nil || s.knowledge == nil {
		out.Available = false
		out.Reason = "retrieval_unavailable"
		return out, nil
	}
	k, e := s.knowledge.Capabilities(ctx)
	if e != nil {
		return nil, e
	}
	if !k.Keyword && !k.Vector {
		out.Available = false
		out.Reason = "retrieval_unavailable"
	}
	return out, nil
}
func (s *CareerAgentService) Create(ctx context.Context, in types.CareerAgentStart) (*types.CareerAgentView, error) {
	if _, e := types.CareerScopeFromContext(ctx); e != nil {
		return nil, e
	}
	if _, e := careeranswer.Prepare(in.Question, []types.CareerNativeIndexHit{}); e != nil {
		return nil, types.ErrCareerNativeInvalid
	}
	if in.QueryIDs == nil || len(in.QueryIDs) > 20 || len(in.Selections) < 1 || len(in.Selections) > 20 {
		return nil, types.ErrCareerNativeInvalid
	}
	seen := map[string]bool{}
	for _, pin := range in.Selections {
		if pin.Generation != 1 || seen[pin.PolicyID] {
			return nil, types.ErrCareerNativeInvalid
		}
		if e := structureIdentity(ctx, pin.PolicyID); e != nil {
			return nil, e
		}
		seen[pin.PolicyID] = true
	}
	seen = map[string]bool{}
	for _, id := range in.QueryIDs {
		if seen[id] {
			return nil, types.ErrCareerNativeInvalid
		}
		if e := structureIdentity(ctx, id); e != nil {
			return nil, e
		}
		seen[id] = true
	}
	if _, _, e := s.readiness.selected(ctx, in.ModelID); e != nil {
		return nil, e
	}
	ready, e := s.Capabilities(ctx)
	if e != nil {
		return nil, e
	}
	if !ready.Available {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	if _, e = s.bindTools(ctx, in.Selections, in.QueryIDs); e != nil {
		return nil, e
	}
	row, e := s.repo.Create(ctx, types.CareerAgentCreate{Question: in.Question, ModelID: in.ModelID, Selections: in.Selections, QueryIDs: in.QueryIDs})
	if e != nil {
		return nil, e
	}
	return s.View(ctx, row.ID)
}
func (s *CareerAgentService) View(ctx context.Context, id string) (*types.CareerAgentView, error) {
	if e := structureIdentity(ctx, id); e != nil {
		return nil, e
	}
	v, e := s.repo.Get(ctx, id)
	if e != nil {
		return nil, e
	}
	return agentView(v)
}
func (s *CareerAgentService) Recent(ctx context.Context) ([]types.CareerAgentSummary, error) {
	if _, e := types.CareerScopeFromContext(ctx); e != nil {
		return nil, e
	}
	rows, e := s.repo.Recent(ctx)
	if e != nil {
		return nil, e
	}
	out := make([]types.CareerAgentSummary, 0, len(rows))
	for i := range rows {
		out = append(out, agentSummary(&rows[i]))
	}
	return out, nil
}
func (s *CareerAgentService) Step(ctx context.Context, id, stepID string) (*types.CareerAgentStepView, error) {
	if e := structureIdentity(ctx, id, stepID); e != nil {
		return nil, e
	}
	bundle, e := s.repo.Get(ctx, id)
	if e != nil {
		return nil, e
	}
	step, e := agentStepIn(bundle, stepID)
	if e != nil {
		return nil, e
	}
	return agentStepView(step)
}
func (s *CareerAgentService) Preview(ctx context.Context, id string, revision int64) (*types.CareerAgentView, error) {
	if e := structureIdentity(ctx, id); e != nil {
		return nil, e
	}
	if revision < 1 {
		return nil, types.ErrCareerNativeInvalid
	}
	bundle, e := s.repo.Get(ctx, id)
	if e != nil {
		return nil, e
	}
	d, binding, e := s.readiness.selected(ctx, bundle.Session.ModelID)
	if e != nil {
		return nil, e
	}
	_, e = s.repo.Issue(ctx, id, revision, types.CareerAgentStepPrepare{ModelID: bundle.Session.ModelID, ModelDigest: d.Digest, CredentialBinding: binding, Provider: d.Provider, ModelName: d.ModelName, Destination: d.Destination})
	if e != nil {
		return nil, e
	}
	return s.View(ctx, id)
}
func (s *CareerAgentService) Cancel(ctx context.Context, id string, revision int64) (*types.CareerAgentView, error) {
	if e := structureIdentity(ctx, id); e != nil {
		return nil, e
	}
	if revision < 1 {
		return nil, types.ErrCareerNativeInvalid
	}
	if e := s.repo.Cancel(ctx, id, revision); e != nil {
		return nil, e
	}
	return s.View(ctx, id)
}
func (s *CareerAgentService) Delete(ctx context.Context, id string, revision int64) error {
	if e := structureIdentity(ctx, id); e != nil {
		return e
	}
	if revision < 1 {
		return types.ErrCareerNativeInvalid
	}
	return s.repo.DeleteAtRevision(ctx, id, revision)
}
func (s *CareerAgentService) failed(ctx context.Context, b types.CareerAgentBinding, code string) (*types.CareerAgentView, error) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if e := s.repo.Fail(cleanup, b, code); e != nil {
		// A concurrent explicit cancellation already made the result terminal.
		// Never overwrite it or turn source deletion into a successful result.
		v, read := s.View(cleanup, b.SessionID)
		if read == nil && (v.Status == "cancelled" || v.Status == "unknown") {
			return v, nil
		}
		return nil, e
	}
	return s.View(cleanup, b.SessionID)
}
func (s *CareerAgentService) generate(ctx context.Context, id string, p *careeragent.Prepared, permit model.Permit) (out *model.Result, err error) {
	defer func() {
		if recover() != nil {
			out = nil
			err = model.ProviderFailure
		}
	}()
	return s.generator.Generate(ctx, id, p, permit)
}
func (s *CareerAgentService) Send(ctx context.Context, id, stepID string, revision int64, approved bool, key string) (*types.CareerAgentView, error) {
	if e := structureIdentity(ctx, id, stepID); e != nil {
		return nil, e
	}
	if !approved || revision < 1 {
		return nil, types.ErrCareerNativeInvalid
	}
	key, e := applicationKey(key)
	if e != nil {
		return nil, types.ErrCareerNativeInvalid
	}
	bundle, e := s.repo.Get(ctx, id)
	if e != nil {
		return nil, e
	}
	step, e := agentStepIn(bundle, stepID)
	if e != nil {
		return nil, e
	}
	if step.Status != "awaiting_consent" {
		return agentView(bundle)
	}
	if bundle.Session.Revision != revision || bundle.Session.HeadStepID == nil || *bundle.Session.HeadStepID != stepID {
		return nil, types.ErrCareerConflict
	}
	selected, _, e := s.readiness.selected(ctx, step.ModelID)
	if e != nil {
		return nil, e
	}
	d, e := s.repo.Consume(ctx, stepID, selected.Digest, key)
	if e != nil {
		return nil, e
	}
	if d.Replayed {
		return s.View(ctx, id)
	}
	p, e := careeragent.ParseState(d.Step.SnapshotJSON)
	if e != nil {
		return s.failed(ctx, d.Binding, "configuration_changed")
	}
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return s.failed(ctx, d.Binding, "configuration_changed")
	}
	call, cancel := context.WithTimeout(api.WithPrivateModelCall(ctx), 30*time.Second)
	permit := model.TrustedPermit(scope, d.Step.ModelID, p, d.Binding, s.repo.Continue)
	done := make(chan struct{})
	go watchCareerSend(call, func(check context.Context) error { return s.repo.Continue(check, d.Binding) }, cancel, done)
	result, e := s.generate(call, d.Step.ModelID, p, permit)
	cancel()
	<-done
	if e != nil {
		code := "provider_failed"
		if errors.Is(e, model.InvalidOutput) {
			code = "invalid_output"
		} else if errors.Is(e, model.Forbidden) || errors.Is(e, model.Unavailable) {
			code = "configuration_changed"
		} else if errors.Is(e, model.Timeout) || errors.Is(e, model.Canceled) {
			code = "cancelled"
		}
		return s.failed(ctx, d.Binding, code)
	}
	if result == nil {
		return s.failed(ctx, d.Binding, "provider_failed")
	}
	if e = s.repo.AcceptModel(ctx, d.Binding, result.CopyRawOutput()); e != nil {
		return s.failed(ctx, d.Binding, "configuration_changed")
	}
	// This can only execute the saved server-local read. It never prepares or
	// sends the next model turn; newly observed evidence requires fresh consent.
	return s.Resume(ctx, id, stepID, revision)
}
func (s *CareerAgentService) executeLocal(ctx context.Context, set *CareerPrivateToolSet, a *careeragent.Action) (out *types.ToolResult, err error) {
	defer func() {
		if recover() != nil {
			out = nil
			err = ErrCareerAgentTool
		}
	}()
	return set.Execute(ctx, a.Tool, a.Arguments)
}
func (s *CareerAgentService) Resume(ctx context.Context, id, stepID string, revision int64) (*types.CareerAgentView, error) {
	if e := structureIdentity(ctx, id, stepID); e != nil {
		return nil, e
	}
	if revision < 1 {
		return nil, types.ErrCareerNativeInvalid
	}
	bundle, e := s.repo.Get(ctx, id)
	if e != nil {
		return nil, e
	}
	step, e := agentStepIn(bundle, stepID)
	if e != nil {
		return nil, e
	}
	if step.Status != "tool_pending" {
		return agentView(bundle)
	}
	if bundle.Session.Revision != revision || bundle.Session.HeadStepID == nil || *bundle.Session.HeadStepID != stepID {
		return nil, types.ErrCareerConflict
	}
	d, _, e := s.readiness.selected(ctx, step.ModelID)
	if e != nil {
		return nil, e
	}
	if d.Digest != step.ModelDigest {
		return nil, types.ErrCareerConflict
	}
	b := types.CareerAgentBindingForStep(step)
	if e = s.repo.Continue(ctx, b); e != nil {
		return nil, e
	}
	p, e := careeragent.ParseState(step.SnapshotJSON)
	if e != nil {
		return nil, types.ErrCareerConflict
	}
	action, e := p.Parse(step.OutputJSON)
	if e != nil || action.Answer != nil {
		return nil, types.ErrCareerConflict
	}
	state := p.State()
	selected := make([]types.CareerKnowledgeSearchSelection, 0, len(state.Sources))
	for _, pin := range state.Sources {
		selected = append(selected, types.CareerKnowledgeSearchSelection{PolicyID: pin.PolicyID, Generation: pin.Generation})
	}
	set, e := s.bindTools(ctx, selected, state.QueryIDs)
	if e != nil {
		return nil, e
	}
	result, toolErr := s.executeLocal(ctx, set, action)
	// Losing the browser request leaves the durable action resumable; changing
	// source/identity/credential/prefs must never persist an invented observation.
	if e = s.repo.Continue(ctx, b); e != nil {
		return nil, e
	}
	hits := []careeragent.Hit{}
	outcome := "unavailable"
	if toolErr == nil && result != nil && result.Success {
		if action.Tool == careeragent.ReadTool {
			var h careeragent.Hit
			if careerjson.Decode([]byte(result.Output), 1024*1024, &h) != nil {
				return nil, types.ErrCareerConflict
			}
			hits = append(hits, h)
		} else {
			var data struct {
				Hits []careeragent.Hit `json:"hits"`
			}
			if careerjson.Decode([]byte(result.Output), 1024*1024, &data) != nil || data.Hits == nil {
				return nil, types.ErrCareerConflict
			}
			hits = data.Hits
		}
		outcome = "success"
	}
	raw, e := json.Marshal(hits)
	if e != nil {
		return nil, types.ErrCareerConflict
	}
	if e = s.repo.Observe(ctx, b, outcome, raw); e != nil {
		return nil, e
	}
	return s.View(ctx, id)
}
