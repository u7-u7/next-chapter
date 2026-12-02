// Package careerinterviewworker executes already-consented persisted runs. It
// registers no endpoint, queue or scheduler and never retries an uncertain send.
package careerinterviewworker

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerinterview"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"strings"
	"time"
)

var ErrUnavailable = errors.New("private interview worker unavailable")
var ErrContext = errors.New("private interview worker context invalid")
var ErrUncertain = errors.New("private interview worker outcome requires reconciliation")
var ErrBusy = errors.New("private interview worker busy")

type generator interface {
	Generate(context.Context, string, *careerinterview.Prepared, careerinterviewmodel.Permit) (*careerinterviewmodel.Result, error)
}
type Worker struct {
	repo      interfaces.CareerInterviewGenerationRepository
	models    interfaces.ModelService
	generator generator
	config    careerinterviewmodel.Config
	now       func() time.Time
	poll      time.Duration
	slot      chan struct{}
}

func New(repo interfaces.CareerInterviewGenerationRepository, models interfaces.ModelService, c careerinterviewmodel.Config) *Worker {
	c.AllowedModelIDs = append([]string(nil), c.AllowedModelIDs...)
	return &Worker{repo: repo, models: models, config: c, generator: careerinterviewmodel.New(models, c), now: time.Now, poll: 250 * time.Millisecond, slot: make(chan struct{}, 1)}
}
func workerContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	for _, key := range []any{types.PrincipalContextKey, types.CallerContextKey, types.TenantIDContextKey, types.UserIDContextKey, types.TenantAPIKeyScopeContextKey} {
		if ctx.Value(key) != nil {
			return false
		}
	}
	return true
}
func ownerContext(ctx context.Context, r types.CareerInterviewRunRecord) (context.Context, error) {
	kind, id, ok := strings.Cut(r.SubjectID, ":")
	p := types.Principal{Type: kind, ID: id}
	if !ok || kind != types.PrincipalWebUser || !p.Valid() || p.StorageID() != r.SubjectID || r.TenantID == 0 {
		return nil, ErrContext
	}
	// Persisted owner transport only, NOT proof of current membership.
	return types.WithPrincipal(context.WithValue(ctx, types.TenantIDContextKey, r.TenantID), p), nil
}
func bindingFromRun(r types.CareerInterviewRunRecord) types.CareerInterviewSendBinding {
	return types.CareerInterviewSendBinding{IntentID: r.IntentID, RunID: r.ID, SessionID: r.SessionID, SessionRevision: r.SessionRevision, ExpectedNextSequence: r.ExpectedNextSequence, Operation: r.Operation, ModelDigest: r.ModelDigest, ProtocolDigest: r.ProtocolDigest, PayloadDigest: r.PayloadDigest, LeaseToken: r.LeaseToken, DeadlineAt: r.DeadlineAt}
}
func adapterBinding(b types.CareerInterviewSendBinding) careerinterviewmodel.Binding {
	return careerinterviewmodel.Binding{IntentID: b.IntentID, RunID: b.RunID, SessionID: b.SessionID, SessionRevision: b.SessionRevision, ExpectedNextSequence: b.ExpectedNextSequence, Operation: b.Operation, ModelDigest: b.ModelDigest, ProtocolDigest: b.ProtocolDigest, PayloadDigest: b.PayloadDigest, LeaseToken: b.LeaseToken, DeadlineAt: b.DeadlineAt}
}

// Run accepts only a worker context without caller identity. The persistent
// repository derives and locks the owner. One local slot limits concurrent work;
// cross-process concurrency is guarded by the repository claim/lease/send fence.
// nil means this invocation is handled, not that the run succeeded or even that
// failure completion changed its state; read persisted status separately.
func (w *Worker) Run(ctx context.Context, runID string) (err error) {
	if !workerContext(ctx) {
		return ErrContext
	}
	id, e := uuid.Parse(runID)
	if e != nil || id == uuid.Nil || id.String() != runID {
		return ErrContext
	}
	if w == nil || !w.config.Enabled || w.repo == nil || w.models == nil || w.generator == nil {
		return ErrUnavailable
	}
	select {
	case w.slot <- struct{}{}:
		defer func() { <-w.slot }()
	default:
		return ErrBusy
	}
	ctx = api.WithPrivateModelCall(ctx)
	var completion *types.CareerInterviewGenerationComplete
	consumedSend := false
	defer func() {
		if recover() != nil {
			err = ErrUncertain
			if completion != nil {
				completion.RawOutput = nil
				if consumedSend {
					completion.FailureCode = "delivery_unknown"
				} else {
					completion.FailureCode = "invalid_input"
				}
			}
		}
		if completion != nil {
			// Keep worker identity-free context, but allow bounded bookkeeping after the
			// transport context was cancelled. This cannot authorize another send.
			finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			ok, e := w.complete(finish, *completion)
			stop()
			completion.RawOutput = nil
			if e != nil || !ok {
				err = ErrUncertain
			}
		}
	}()
	lease, e := w.repo.Claim(ctx, runID, w.now())
	if e != nil {
		return ErrUncertain
	}
	if lease == nil {
		return nil
	}
	if lease.Run.ID != runID || lease.Run.Status != "running" || lease.Binding != bindingFromRun(lease.Run) {
		return ErrUncertain
	}
	completion = &types.CareerInterviewGenerationComplete{Binding: lease.Binding, FailureCode: "invalid_input"}
	if lease.Input.Operation != lease.Binding.Operation || lease.Input.SessionRevision != lease.Binding.SessionRevision || lease.Input.ExpectedNextSequence != lease.Binding.ExpectedNextSequence {
		return nil
	}
	p, e := careerinterview.Prepare(lease.Input)
	if e != nil {
		return nil
	}
	payload, e := careerinterviewmodel.PayloadDigest(p)
	if e != nil || payload != lease.Binding.PayloadDigest {
		return nil
	}
	protocol, e := careerinterviewmodel.ProtocolDigest(lease.Input)
	if e != nil || protocol != lease.Binding.ProtocolDigest {
		completion.FailureCode = "configuration_changed"
		return nil
	}
	callCtx, cancel := context.WithDeadline(ctx, lease.Binding.DeadlineAt)
	defer cancel()
	modelCtx, e := ownerContext(callCtx, lease.Run)
	if e != nil {
		return nil
	}
	scope, e := types.CareerScopeFromContext(modelCtx)
	if e != nil {
		return nil
	}
	if callCtx.Err() != nil {
		completion.FailureCode = "cancelled"
		return nil
	}
	selected, e := careerinterviewmodel.Select(modelCtx, w.models, w.config, lease.Run.ModelID)
	if e != nil {
		completion.FailureCode = "model_unavailable"
		return nil
	}
	if selected.Digest != lease.Binding.ModelDigest {
		completion.FailureCode = "configuration_changed"
		return nil
	}
	consumed, e := w.repo.ConsumeSend(ctx, lease.Binding, w.now())
	if e != nil {
		completion = nil
		return ErrUncertain
	}
	if !consumed {
		completion = nil
		return nil
	}
	consumedSend = true
	completion.FailureCode = "delivery_unknown"
	expected := adapterBinding(lease.Binding)
	fence := func(adapterCtx context.Context, b careerinterviewmodel.Binding) error {
		if b != expected || adapterCtx.Err() != nil {
			return ErrUncertain
		}
		check, stop := context.WithTimeout(callCtx, time.Second)
		defer stop()
		ok, e := w.repo.ContinueSend(check, lease.Binding, w.now())
		if e != nil || !ok {
			return ErrUncertain
		}
		return nil
	}
	permit := careerinterviewmodel.TrustedPermit(scope, lease.Run.ModelID, p, expected, fence)
	done := make(chan struct{})
	go w.watch(callCtx, lease.Binding, cancel, done)
	// Always stop/join polling, including adapter panic; never leave a private
	// source access watcher running after this worker invocation returns.
	func() {
		defer func() { cancel(); <-done }()
		output, e := w.generator.Generate(modelCtx, lease.Run.ModelID, p, permit)
		if e != nil || output == nil {
			return
		}
		raw := output.CopyRawOutput()
		if len(raw) == 0 || len(raw) > types.CareerInterviewMaxOutputBytes {
			return
		}
		completion.RawOutput = raw
		completion.FailureCode = ""
	}()
	return nil
}
func (w *Worker) complete(ctx context.Context, in types.CareerInterviewGenerationComplete) (ok bool, err error) {
	defer func() {
		if recover() != nil {
			ok = false
			err = ErrUncertain
		}
	}()
	return w.repo.Complete(ctx, in, w.now())
}
func (w *Worker) watch(ctx context.Context, b types.CareerInterviewSendBinding, cancel context.CancelFunc, done chan<- struct{}) {
	defer close(done)
	defer func() {
		if recover() != nil {
			cancel()
		}
	}()
	interval := w.poll
	if interval <= 0 {
		interval = 250 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check, stop := context.WithTimeout(ctx, time.Second)
			ok, e := w.repo.ContinueSend(check, b, w.now())
			stop()
			if e != nil || !ok {
				cancel()
				return
			}
		}
	}
}
