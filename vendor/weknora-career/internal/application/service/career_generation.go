package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/application/careerrewritemodel"
	"github.com/Tencent/WeKnora/internal/infrastructure/careercompose"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
)

// Each enabled operation requires its own trusted configuration and durable
// consent. Neither a layout review nor enabling ordering authorizes rewriting.
type CareerGenerationWorker struct {
	repo           interfaces.CareerGenerationRepository
	models         interfaces.ModelService
	queue          interfaces.TaskEnqueuer
	generator      *careercompositionmodel.Generator
	rewriter       *careerrewritemodel.Generator
	orderingConfig careercompositionmodel.Config
	rewriteConfig  careerrewritemodel.Config
	enabled        bool
	workers        chan struct{}
	now            func() time.Time
	watchInterval  time.Duration
}

func NewCareerGenerationWorker(repo interfaces.CareerGenerationRepository, models interfaces.ModelService, queue interfaces.TaskEnqueuer, config careercompositionmodel.Config, rewrite ...careerrewritemodel.Config) *CareerGenerationWorker {
	config.AllowedModelIDs = append([]string(nil), config.AllowedModelIDs...)
	var textConfig careerrewritemodel.Config
	if len(rewrite) == 1 {
		textConfig = rewrite[0]
		textConfig.AllowedModelIDs = append([]string(nil), textConfig.AllowedModelIDs...)
	}
	return &CareerGenerationWorker{repo: repo, models: models, queue: queue, generator: careercompositionmodel.New(models, config), rewriter: careerrewritemodel.New(models, textConfig), orderingConfig: config, rewriteConfig: textConfig, enabled: config.Enabled || textConfig.Enabled, watchInterval: 250 * time.Millisecond, workers: make(chan struct{}, 2), now: func() time.Time { return time.Now().UTC() }}
}
func generationWorkerContext(ctx context.Context) bool {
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
func generationDigest(v any) (string, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return "", e
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
func generationPrepared(l *types.CareerGenerationLease) (*careercompose.Prepared, error) {
	if l == nil || l.Run == nil || l.Sources == nil || l.BoundaryReview == nil || l.Token == "" {
		return nil, careercompose.ErrInvalid
	}
	b := l.BoundaryReview
	blocks := make([]careercompose.ConfirmedBlock, 0, len(b.Blocks))
	for _, v := range b.Blocks {
		blocks = append(blocks, careercompose.ConfirmedBlock{ID: v.ID, GroupIDs: append([]string(nil), v.GroupIDs...), Confirmed: v.Confirmed, Movable: v.Movable})
	}
	return careercompose.PrepareWithBlocks(l.Sources.Resume, l.Sources.Job, careercompose.BoundaryReview{ResumeID: b.ResumeID, ResumeRevision: b.ResumeRevision, ResumeBasis: b.ResumeBasis, JobID: b.JobID, JobRevision: b.JobRevision, JobBasis: b.JobBasis, Blocks: blocks})
}
func generationOwnerContext(ctx context.Context, r *types.CareerGenerationRun) (context.Context, error) {
	if r == nil || r.TenantID == 0 || !strings.HasPrefix(r.SubjectID, "web_user:") || len(r.SubjectID) <= 9 {
		return nil, types.ErrCareerUnauthorized
	}
	// This context transports persisted identity to the model selector. It is not
	// proof of current membership: Claim, ConsumeSend and Complete check that in DB.
	principal := types.Principal{Type: types.PrincipalWebUser, ID: strings.TrimPrefix(r.SubjectID, "web_user:")}.Normalize()
	if !principal.Valid() || principal.StorageID() != r.SubjectID {
		return nil, types.ErrCareerUnauthorized
	}
	return types.WithPrincipal(context.WithValue(ctx, types.TenantIDContextKey, r.TenantID), principal), nil
}
func (w *CareerGenerationWorker) Handle(ctx context.Context, task *asynq.Task) (result error) {
	if !generationWorkerContext(ctx) {
		return errors.New("invalid private generation worker context")
	}
	if w == nil || !w.enabled || w.repo == nil || w.models == nil {
		return errors.New("private generation unavailable")
	}
	select {
	case w.workers <- struct{}{}:
		defer func() { <-w.workers }()
	case <-ctx.Done():
		return errors.New("private generation interrupted")
	default:
		return nil
	}
	var lease *types.CareerGenerationLease
	consumedSend := false
	completion := types.CareerGenerationCompletion{}
	// Any uncertain transport/panic after consumption is never replayed. A failed
	// completion is handled by durable reconciliation, not a new vendor request.
	defer func() {
		if recover() != nil {
			completion.Status = types.CareerGenerationFailed
			completion.SafeCode = "model_failed"
			if consumedSend {
				completion.Status = types.CareerGenerationUnknown
				completion.SafeCode = "delivery_unknown"
			}
			completion.ProposalJSON = nil
			result = errors.New("private generation interrupted")
		}
		if lease != nil && lease.Run != nil && completion.RunID != "" {
			c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err := w.complete(c, completion)
			if err != nil {
				result = errors.New("private generation completion unavailable")
			}
		}
	}()
	if task == nil || task.Type() != types.TypeCareerGeneration || len(task.Payload()) > 128 {
		return errors.New("invalid private generation task")
	}
	var payload struct {
		RunID string `json:"run_id"`
	}
	if json.Unmarshal(task.Payload(), &payload) != nil {
		return errors.New("invalid private generation task")
	}
	id, e := uuid.Parse(payload.RunID)
	canonical, _ := json.Marshal(payload)
	if e != nil || id == uuid.Nil || id.String() != payload.RunID || !bytes.Equal(canonical, task.Payload()) {
		return errors.New("invalid private generation task")
	}
	lease, e = w.repo.Claim(ctx, payload.RunID, w.now())
	if e != nil {
		return errors.New("private generation claim unavailable")
	}
	if lease == nil {
		return nil
	}
	if lease.Run == nil || lease.Run.ID != payload.RunID || lease.Token == "" {
		return errors.New("invalid private generation lease")
	}
	completion = types.CareerGenerationCompletion{RunID: lease.Run.ID, LeaseToken: lease.Token, Status: types.CareerGenerationFailed, SafeCode: "source_changed"}
	prepared, e := prepareGenerationOperation(lease)
	if e != nil {
		return nil
	}
	digest := prepared.digest
	if digest != lease.Run.PayloadDigest {
		return nil
	}
	if !w.operationEnabled(lease.Run) {
		completion.SafeCode = "model_unavailable"
		return nil
	}
	callCtx, cancel := context.WithDeadline(api.WithPrivateModelCall(ctx), lease.Run.DeadlineAt)
	defer cancel()
	modelCtx, e := generationOwnerContext(callCtx, lease.Run)
	if e != nil {
		return nil
	}
	if modelCtx.Err() != nil {
		return nil
	}
	completion.SafeCode = "model_unavailable"
	model, e := w.models.GetModelByID(modelCtx, lease.Run.ModelID)
	if e != nil || model == nil {
		return nil
	}
	// Copy all configuration fields before hashing or issuing a permit; never use
	// GetChatModel's mutable reread/hidden cloud-credential fallback.
	raw, e := json.Marshal(model)
	if e != nil {
		return nil
	}
	var snapshot types.Model
	if json.Unmarshal(raw, &snapshot) != nil {
		return nil
	}
	snapshot.CareerCredentialBinding = model.CareerCredentialBinding
	if snapshot.ID != lease.Run.ModelID || snapshot.TenantID != lease.Run.TenantID || snapshot.Status != types.ModelStatusActive || snapshot.Type != types.ModelTypeKnowledgeQA || snapshot.Source != types.ModelSourceRemote {
		return nil
	}
	modelDigest, e := careercompositionmodel.SnapshotDigest(&snapshot)
	if e != nil || modelDigest != lease.Run.ModelDigest {
		return nil
	}
	scope, e := types.CareerScopeFromContext(modelCtx)
	if e != nil {
		return nil
	}
	consumed, e := w.repo.ConsumeSend(ctx, lease.Run.ID, lease.Token, modelDigest, digest, w.now())
	if e != nil {
		completion = types.CareerGenerationCompletion{}
		return errors.New("private generation delivery authorization unavailable")
	}
	if !consumed {
		completion = types.CareerGenerationCompletion{}
		return nil
	}
	consumedSend = true
	completion.Status = types.CareerGenerationUnknown
	completion.SafeCode = "delivery_unknown"
	// Poll durable fencing during the transport. Cancellation is best effort at
	// the provider boundary; consumed delivery remains non-replayable regardless.
	watchDone := make(chan struct{})
	go w.watchSend(callCtx, lease, cancel, watchDone)
	proposalJSON, e := w.generateOperation(modelCtx, lease, &snapshot, scope, prepared)
	cancel()
	<-watchDone
	if e != nil {
		switch e {
		case careercompositionmodel.Unavailable, careercompositionmodel.Forbidden, careercompositionmodel.InvalidInput:
			completion.Status = types.CareerGenerationFailed
			completion.SafeCode = "model_unavailable"
		case careercompositionmodel.InvalidOutput:
			completion.Status = types.CareerGenerationFailed
			completion.SafeCode = "invalid_model_output"
		}
		return nil
	}
	if len(proposalJSON) == 0 {
		return nil
	}
	completion.Status = types.CareerGenerationSucceeded
	completion.SafeCode = ""
	completion.ProposalJSON = proposalJSON
	return nil
}

// A repository panic must not escape task middleware with private diagnostics.
func (w *CareerGenerationWorker) complete(ctx context.Context, c types.CareerGenerationCompletion) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("private generation completion unavailable")
		}
	}()
	_, err = w.repo.Complete(ctx, c, w.now())
	return err
}

// Reconcile never dispatches consumed rows, even if a repository regression
// incorrectly returns one. Every task uses MaxRetry(0); persisted reconciliation
// may requeue only an attempt that has not consumed send authorization.
func (w *CareerGenerationWorker) Reconcile(ctx context.Context) (result error) {
	defer func() {
		if recover() != nil {
			result = errors.New("private generation reconciliation unavailable")
		}
	}()
	if !generationWorkerContext(ctx) {
		return errors.New("invalid private generation worker context")
	}
	if w == nil || !w.enabled || w.repo == nil || w.queue == nil {
		return errors.New("private generation unavailable")
	}
	runs, e := w.repo.Reconcile(ctx, w.now(), 100)
	if e != nil {
		return errors.New("private generation reconciliation unavailable")
	}
	for _, r := range runs {
		if ctx.Err() != nil {
			return errors.New("private generation interrupted")
		}
		if r == nil || r.Status != types.CareerGenerationQueued || r.SendConsumedAt != nil || r.DeliveryMayHaveOccurred {
			continue
		}
		id, e := uuid.Parse(r.ID)
		if e != nil || id == uuid.Nil || id.String() != r.ID {
			continue
		}
		payload, _ := json.Marshal(struct {
			RunID string `json:"run_id"`
		}{r.ID})
		_, e = w.queue.Enqueue(asynq.NewTask(types.TypeCareerGeneration, payload), asynq.TaskID("career-generation-"+r.ID+"-"+strconv.Itoa(r.Dispatches)), asynq.Queue(types.QueueDefault), asynq.MaxRetry(0), asynq.Timeout(65*time.Second))
		if e != nil {
			return errors.New("private generation dispatch unavailable")
		}
	}
	return nil
}

// watchSend fails closed on a lost database check and never logs source/error
// details. The local transport is cancelled; no remote revocation is claimed.
func (w *CareerGenerationWorker) watchSend(ctx context.Context, lease *types.CareerGenerationLease, cancel context.CancelFunc, done chan<- struct{}) {
	defer close(done)
	defer func() {
		if recover() != nil {
			cancel()
		}
	}()
	interval := w.watchInterval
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
			check, stop := context.WithTimeout(context.Background(), time.Second)
			ok, err := w.repo.ContinueSend(check, lease.Run.ID, lease.Token, w.now())
			stop()
			if err != nil || !ok {
				cancel()
				return
			}
		}
	}
}
