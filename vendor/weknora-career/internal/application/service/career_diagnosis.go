package service

import (
	"context"
	"encoding/json"
	"reflect"
	"sync"
	"time"

	model "github.com/Tencent/WeKnora/internal/application/careerdiagnosismodel"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerdiagnosis"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// CareerDiagnosisService keeps one report's disclosure and persisted operations
// separate from local rules, composition ordering and rewriting.
type CareerDiagnosisService struct {
	repo      interfaces.CareerDiagnosisRepository
	members   interfaces.CareerRepository
	models    interfaces.ModelService
	queue     interfaces.TaskEnqueuer
	config    model.Config
	generator *model.Generator
	ctx       context.Context
	cancel    context.CancelFunc
	mu        sync.Mutex
	closing   bool
	active    sync.WaitGroup
	slots     chan struct{}
}

func NewCareerDiagnosisService(repo interfaces.CareerDiagnosisRepository, members interfaces.CareerRepository, models interfaces.ModelService, queue interfaces.TaskEnqueuer, cfg model.Config) *CareerDiagnosisService {
	cfg.AllowedModelIDs = append([]string(nil), cfg.AllowedModelIDs...)
	ctx, cancel := context.WithCancel(context.Background())
	return &CareerDiagnosisService{repo: repo, members: members, models: models, queue: queue, config: cfg, generator: model.New(models, cfg), ctx: ctx, cancel: cancel, slots: make(chan struct{}, 2)}
}
func (s *CareerDiagnosisService) Capabilities(ctx context.Context) (*types.CareerDiagnosisCapabilities, error) {
	if _, e := types.CareerScopeFromContext(ctx); e != nil {
		return nil, e
	}
	out := &types.CareerDiagnosisCapabilities{Reason: "disabled", Models: []types.CareerDiagnosisChoice{}}
	if s == nil || s.members == nil {
		return out, nil
	}
	if _, e := s.members.GetProfile(ctx); e != nil {
		return nil, e
	}
	if !s.config.Enabled || s.queue == nil {
		return out, nil
	}
	for _, id := range s.config.AllowedModelIDs {
		v, e := model.Select(ctx, s.models, s.config, id)
		if e == nil && v != nil {
			out.Models = append(out.Models, v.Choice)
		}
	}
	out.Available = len(out.Models) > 0
	if out.Available {
		out.Reason = "ready"
	} else {
		out.Reason = "model_context_unavailable"
	}
	return out, nil
}
func (s *CareerDiagnosisService) Create(ctx context.Context, doc, ver string, in types.CareerDiagnosisCreateWrite) (*types.CareerDiagnosisReport, error) {
	if s == nil || s.repo == nil || s.queue == nil {
		return nil, types.ErrCareerDiagnosisUnavailable
	}
	if e := structureIdentity(ctx, doc, ver, in.ExtractionRunID); e != nil {
		return nil, e
	}
	if in.Review != nil && (in.Review.Revision < 1 || in.Review.Revision > 50 || !validTaskUUID(in.Review.StructureID)) {
		return nil, types.ErrCareerDiagnosisInvalid
	}
	key, e := careerRequestKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	selected, e := model.Select(ctx, s.models, s.config, in.ModelID)
	if e != nil {
		return nil, e
	}
	source, e := s.repo.Source(ctx, doc, ver, in.ExtractionRunID, in.Review)
	if e != nil {
		return nil, e
	}
	plan, e := careerdiagnosis.Plan(source, selected.Choice.Profile)
	if e != nil {
		return nil, e
	}
	return s.repo.Create(ctx, types.CareerDiagnosisCreate{DocumentID: doc, VersionID: ver, ExtractionRunID: in.ExtractionRunID, Review: in.Review, Model: selected.Choice, ModelDigest: selected.Digest, RequestKey: key, Plan: plan})
}
func (s *CareerDiagnosisService) Get(ctx context.Context, id string) (*types.CareerDiagnosisReport, error) {
	return s.repo.Get(ctx, id)
}
func (s *CareerDiagnosisService) List(ctx context.Context, doc, ver string, limit, offset int) ([]types.CareerDiagnosisReport, int64, error) {
	return s.repo.List(ctx, doc, ver, limit, offset)
}
func (s *CareerDiagnosisService) Issue(ctx context.Context, report, call string) (*types.CareerDiagnosisIntentView, error) {
	v, c, _, e := s.repo.Ready(ctx, report, call)
	if e != nil {
		return nil, e
	}
	selected, e := model.Select(ctx, s.models, s.config, v.ModelID)
	if e != nil {
		return nil, e
	}
	if selected.Digest != v.ModelDigest || !reflect.DeepEqual(selected.Choice, v.Model) {
		return nil, types.ErrCareerConflict
	}
	if e = model.Fits(c.Input, v.Model.Profile); e != nil {
		return nil, e
	}
	digest, e := generationDigest(c.Input)
	if e != nil {
		return nil, e
	}
	protocol, e := model.ProtocolDigest(c.Input)
	if e != nil {
		return nil, e
	}
	intent, e := s.repo.Issue(ctx, report, call, v.ModelDigest, digest, protocol, *c.Input)
	if e != nil {
		return nil, e
	}
	return s.Intent(ctx, intent.ID)
}
func (s *CareerDiagnosisService) Intent(ctx context.Context, id string) (*types.CareerDiagnosisIntentView, error) {
	intent, r, c, e := s.repo.Intent(ctx, id)
	if e != nil {
		return nil, e
	}
	out := &types.CareerDiagnosisIntentView{ID: intent.ID, ReportID: r.ID, CallID: c.ID, Model: r.Model, CreatedAt: intent.CreatedAt, ExpiresAt: intent.ExpiresAt, Consumed: intent.ConsumedAt != nil}
	if out.Consumed {
		return out, nil
	}
	messages, e := model.Messages(c.Input)
	if e != nil {
		return nil, e
	}
	protocol, e := model.ProtocolDigest(c.Input)
	if e != nil || protocol != intent.ProtocolDigest {
		return nil, types.ErrCareerConflict
	}
	raw, e := json.Marshal(c.Input)
	if e != nil {
		return nil, e
	}
	out.Messages = messages
	out.ExactPayload = raw
	return out, nil
}
func (s *CareerDiagnosisService) Confirm(ctx context.Context, id string, in types.CareerDiagnosisConfirmWrite) (*types.CareerDiagnosisReport, error) {
	if !in.Approved {
		return nil, types.ErrCareerDiagnosisInvalid
	}
	key, e := careerRequestKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	intent, v, _, e := s.repo.Intent(ctx, id)
	if e != nil {
		return nil, e
	}
	digest := ""
	if intent.ConsumedAt == nil {
		selection, e := model.Select(ctx, s.models, s.config, v.ModelID)
		if e != nil {
			return nil, e
		}
		if !reflect.DeepEqual(selection.Choice, v.Model) {
			return nil, types.ErrCareerConflict
		}
		digest = selection.Digest
	}
	report, call, e := s.repo.Confirm(ctx, id, key, digest)
	if e != nil {
		return nil, e
	}
	if s.config.Enabled && s.queue != nil {
		if e = s.enqueue(ctx, call); e != nil {
			return nil, e
		}
	}
	return s.repo.Get(ctx, report)
}
func (s *CareerDiagnosisService) Cancel(ctx context.Context, id string) (*types.CareerDiagnosisReport, error) {
	return s.repo.Cancel(ctx, id)
}
func (s *CareerDiagnosisService) Findings(ctx context.Context, id string, limit, offset int) ([]types.CareerDiagnosisFinding, int64, error) {
	return s.repo.Findings(ctx, id, limit, offset)
}
func (s *CareerDiagnosisService) GetReview(ctx context.Context, id string, revision int) (*types.CareerDiagnosisReview, error) {
	return s.repo.GetReview(ctx, id, revision)
}
func (s *CareerDiagnosisService) Review(ctx context.Context, id string, in types.CareerDiagnosisReviewWrite) (*types.CareerDiagnosisReview, error) {
	return s.repo.Review(ctx, id, in)
}
func (s *CareerDiagnosisService) Run(ctx context.Context) error {
	timer := time.NewTicker(15 * time.Second)
	defer timer.Stop()
	for {
		if s.config.Enabled {
			bounded, stop := context.WithTimeout(ctx, 10*time.Second)
			// Pending database facts remain authoritative after a failed sweep.
			_ = s.Reconcile(bounded)
			stop()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
}
func (s *CareerDiagnosisService) Reconcile(ctx context.Context) error {
	if !generationWorkerContext(ctx) || !s.config.Enabled {
		return types.ErrCareerDiagnosisUnavailable
	}
	ids, e := s.repo.Pending(ctx)
	if e != nil {
		return e
	}
	for _, id := range ids {
		if e = s.enqueue(ctx, id); e != nil {
			return e
		}
	}
	return nil
}
func (s *CareerDiagnosisService) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.closing = true
	s.cancel()
	s.mu.Unlock()
	done := make(chan struct{})
	go func() { s.active.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
