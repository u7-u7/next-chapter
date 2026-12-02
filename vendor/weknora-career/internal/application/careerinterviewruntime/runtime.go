// Package careerinterviewruntime supplies disabled-by-default scheduling only.
// It registers nothing itself and never broadens persisted interview consent.
package careerinterviewruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewworker"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"sync"
	"sync/atomic"
	"time"
)

var ErrUnavailable = errors.New("private interview runtime unavailable")
var ErrShutdown = errors.New("private interview runtime shutdown incomplete")

// Probe must use the SAME native Redis connection configuration, with a
// context-aware Ping. asynq.Client.Ping itself ignores context and is unsuitable.
// This trusted integration callback is not an HTTP input or a sync queue fallback.
type Probe func(context.Context) error
type nativeQueue interface {
	EnqueueContext(context.Context, *asynq.Task, ...asynq.Option) (*asynq.TaskInfo, error)
}
type runner interface {
	Run(context.Context, string) error
}
type Runtime struct {
	repo                              interfaces.CareerInterviewGenerationRepository
	queue                             nativeQueue
	probe                             Probe
	worker                            runner
	cfg                               careerinterviewmodel.Config
	now                               func() time.Time
	interval, freshness, probeTimeout time.Duration
	healthy                           atomic.Bool
	lastHealthy                       atomic.Int64
	mu                                sync.Mutex
	started, closed                   bool
	root                              context.Context
	cancel                            context.CancelFunc
	loopDone, drained                 chan struct{}
	active                            int
	drainClosed                       bool
	wake                              chan struct{}
}

// New has no network calls or goroutines. Only an actual native Asynq client is
// accepted publicly; TaskEnqueuer/SyncTaskExecutor cannot enable this runtime.
func New(repo interfaces.CareerInterviewGenerationRepository, models interfaces.ModelService, client *asynq.Client, probe Probe, raw *config.CareerInterviewGenerationConfig) *Runtime {
	var q nativeQueue
	if client != nil {
		q = client
	}
	enabled, ids, seconds := raw.PrivateInterviewGeneration()
	cfg := careerinterviewmodel.Config{Enabled: enabled && q != nil && probe != nil && models != nil && repo != nil, AllowedModelIDs: ids, Timeout: time.Duration(seconds) * time.Second}
	return newRuntime(repo, q, probe, careerinterviewworker.New(repo, models, cfg), cfg)
}
func newRuntime(repo interfaces.CareerInterviewGenerationRepository, q nativeQueue, probe Probe, w runner, cfg careerinterviewmodel.Config) *Runtime {
	cfg.AllowedModelIDs = append([]string(nil), cfg.AllowedModelIDs...)
	if repo == nil || q == nil || probe == nil || w == nil {
		cfg.Enabled = false
	}
	return &Runtime{repo: repo, queue: q, probe: probe, worker: w, cfg: cfg, now: time.Now, interval: 15 * time.Second, freshness: 30 * time.Second, probeTimeout: 2 * time.Second, loopDone: make(chan struct{}), drained: make(chan struct{}), wake: make(chan struct{}, 1)}
}

// ModelConfig is static deployment policy, NOT live readiness. Production
// service capabilities/Issue/unconsumed Confirm must additionally call Ready.
// Consumed-intent recovery and history must remain readable when Ready is false.
func (r *Runtime) ModelConfig() careerinterviewmodel.Config {
	if r == nil {
		return careerinterviewmodel.Config{}
	}
	c := r.cfg
	c.AllowedModelIDs = append([]string(nil), c.AllowedModelIDs...)
	return c
}
func (r *Runtime) Ready() bool {
	if r == nil || !r.cfg.Enabled || !r.healthy.Load() {
		return false
	}
	r.mu.Lock()
	active := r.started && !r.closed
	r.mu.Unlock()
	if !active {
		return false
	}
	age := r.now().Sub(time.Unix(0, r.lastHealthy.Load()))
	return age >= 0 && age < r.freshness
}

// Start is explicit. Disabled configuration creates no goroutine and performs
// no health check. Enabled runtime remains unavailable until a successful probe.
func (r *Runtime) Start(parent context.Context) error {
	if r == nil {
		return ErrUnavailable
	}
	if !r.cfg.Enabled {
		return nil
	}
	if parent == nil {
		return ErrUnavailable
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return ErrUnavailable
	}
	if r.started {
		return nil
	}
	r.started = true
	r.root, r.cancel = context.WithCancel(parent)
	go r.loop()
	return nil
}
func (r *Runtime) Wake() {
	if r == nil || !r.cfg.Enabled {
		return
	}
	select {
	case r.wake <- struct{}{}:
	default:
	}
}
func (r *Runtime) loop() {
	defer close(r.loopDone)
	defer r.healthy.Store(false)
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		r.cycle(r.root)
		select {
		case <-r.root.Done():
			return
		case <-ticker.C:
		case <-r.wake:
		}
	}
}
func (r *Runtime) cycle(ctx context.Context) {
	defer func() {
		if recover() != nil {
			r.healthy.Store(false)
		}
	}()
	if ctx.Err() != nil {
		r.healthy.Store(false)
		return
	}
	check, stop := context.WithTimeout(ctx, r.probeTimeout)
	err := r.probe(check)
	probeContextErr := check.Err()
	stop()
	if err != nil || probeContextErr != nil || ctx.Err() != nil {
		r.healthy.Store(false)
		return
	}
	r.lastHealthy.Store(r.now().UnixNano())
	r.healthy.Store(true)
	call, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if r.reconcile(call) != nil {
		r.healthy.Store(false)
	}
}
func validRunID(id string) bool {
	v, e := uuid.Parse(id)
	return e == nil && v != uuid.Nil && v.String() == id
}
func taskPayload(runID string) []byte {
	b, _ := json.Marshal(struct {
		RunID string `json:"run_id"`
	}{runID})
	return b
}
func (r *Runtime) reconcile(ctx context.Context) error {
	runs, err := r.repo.Reconcile(ctx, r.now(), 100)
	if err != nil {
		return ErrUnavailable
	}
	for _, run := range runs {
		if ctx.Err() != nil {
			return ErrUnavailable
		}
		if run.Status != "queued" || run.SendConsumedAt != nil || run.DeliveryMayHaveOccurred || run.LeaseToken != "" || !validRunID(run.ID) || !r.now().Before(run.DeadlineAt) {
			continue
		}
		// Broker active/archive state is not business Claim authority. A process
		// can die before PG Claim and leave that transport ID reserved in the archive.
		// Use Asynq's fresh UUID per dispatch; only the unchanged PG run/lease
		// and ConsumeSend fences may authorize one body, even with duplicates.
		_, err = r.queue.EnqueueContext(ctx, asynq.NewTask(types.TypeCareerInterviewGeneration, taskPayload(run.ID)), asynq.Queue(types.QueueDefault), asynq.MaxRetry(0), asynq.Timeout(35*time.Second), asynq.Retention(0))
		if err != nil && !errors.Is(err, asynq.ErrTaskIDConflict) {
			return ErrUnavailable
		}
	}
	return nil
}

// Handle ACKs safe worker outcomes, including Busy/Uncertain: PG is authoritative.
// A transport may be archived after a pre-Claim crash; only Reconcile can
// enqueue another fresh transport for that same unclaimed PG run;
// running/consumed/unknown rows never qualify. ACK is not business success.
func (r *Runtime) Handle(ctx context.Context, task *asynq.Task) error {
	if r == nil || !r.Ready() || task == nil || task.Type() != types.TypeCareerInterviewGeneration || len(task.Payload()) > 64 {
		return nil
	}
	var payload struct {
		RunID string `json:"run_id"`
	}
	if json.Unmarshal(task.Payload(), &payload) != nil || !validRunID(payload.RunID) || !bytes.Equal(task.Payload(), taskPayload(payload.RunID)) {
		return nil
	}
	r.mu.Lock()
	if r.closed || !r.started {
		r.mu.Unlock()
		return nil
	}
	r.active++
	root := r.root
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.active--
		if r.closed && r.active == 0 && !r.drainClosed {
			close(r.drained)
			r.drainClosed = true
		}
		r.mu.Unlock()
	}()
	// Do not let private panic details escape generic task recovery/logging.
	defer func() { _ = recover() }()
	call, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(root, cancel)
	defer stop()
	_ = r.worker.Run(call, payload.RunID)
	return nil
}

// Stop does not close the shared Asynq client. Cancel polling/in-flight worker
// contexts and await bounded cleanup; no remote retraction or memory erasure claim.
func (r *Runtime) Stop(ctx context.Context) error {
	if r == nil {
		return nil
	}
	r.healthy.Store(false)
	r.mu.Lock()
	r.closed = true
	if r.cancel != nil {
		r.cancel()
	}
	started := r.started
	if r.active == 0 && !r.drainClosed {
		close(r.drained)
		r.drainClosed = true
	}
	r.mu.Unlock()
	if started {
		select {
		case <-r.loopDone:
		case <-ctx.Done():
			return ErrShutdown
		}
	}
	select {
	case <-r.drained:
		return nil
	case <-ctx.Done():
		return ErrShutdown
	}
}
