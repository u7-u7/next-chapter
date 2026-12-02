package careerinterviewruntime

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewworker"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type repoDouble struct {
	interfaces.CareerInterviewGenerationRepository
	runs  []types.CareerInterviewRunRecord
	calls atomic.Int32
	err   error
}

func (r *repoDouble) Reconcile(context.Context, time.Time, int) ([]types.CareerInterviewRunRecord, error) {
	r.calls.Add(1)
	return r.runs, r.err
}

type enqueueRecord struct {
	payload string
	kind    string
	opts    []asynq.Option
}
type queueDouble struct {
	mu      sync.Mutex
	records []enqueueRecord
	err     error
}

func (q *queueDouble) EnqueueContext(_ context.Context, task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.records = append(q.records, enqueueRecord{string(task.Payload()), task.Type(), opts})
	return nil, q.err
}
func (q *queueDouble) snapshot() []enqueueRecord {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]enqueueRecord(nil), q.records...)
}

type runFunc func(context.Context, string) error

func (f runFunc) Run(ctx context.Context, id string) error { return f(ctx, id) }
func fixture() (*Runtime, *repoDouble, *queueDouble) {
	repo := &repoDouble{}
	queue := &queueDouble{}
	r := newRuntime(repo, queue, func(context.Context) error { return nil }, runFunc(func(context.Context, string) error { return nil }), careerinterviewmodel.Config{Enabled: true, AllowedModelIDs: []string{"configured"}, Timeout: 30 * time.Second})
	return r, repo, queue
}
func closeRuntime(t *testing.T, r *Runtime) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, r.Stop(ctx))
}
func startReady(t *testing.T, r *Runtime) {
	t.Helper()
	require.NoError(t, r.Start(context.Background()))
	require.Eventually(t, r.Ready, time.Second, time.Millisecond)
}
func TestNewAndDisabledStartHaveNoSideEffects(t *testing.T) {
	r, repo, queue := fixture()
	var probes atomic.Int32
	r.probe = func(context.Context) error { probes.Add(1); return nil }
	r.cfg.Enabled = false
	require.False(t, r.Ready())
	require.NoError(t, r.Start(context.Background()))
	r.Wake()
	require.NoError(t, r.Handle(context.Background(), asynq.NewTask(types.TypeCareerInterviewGeneration, taskPayload(uuid.NewString()))))
	require.False(t, r.started)
	require.Zero(t, probes.Load())
	require.Zero(t, repo.calls.Load())
	require.Empty(t, queue.snapshot())
	closeRuntime(t, r)
	// A configured allowlist cannot activate a missing native client or probe.
	raw := &config.CareerInterviewGenerationConfig{Enabled: true, AllowedModelIDs: []string{"configured"}}
	public := New(repo, nil, nil, nil, raw)
	require.False(t, public.ModelConfig().Enabled)
	require.False(t, public.Ready())
}
func TestReadyRequiresRecentProbeAndDropsOnFailureShutdown(t *testing.T) {
	r, _, _ := fixture()
	var fail atomic.Bool
	r.probe = func(ctx context.Context) error {
		if fail.Load() {
			return errors.New("private redis diagnostics")
		}
		return nil
	}
	require.False(t, r.Ready())
	startReady(t, r)
	r.lastHealthy.Store(time.Now().Add(-time.Minute).UnixNano())
	require.False(t, r.Ready())
	r.Wake()
	require.Eventually(t, r.Ready, time.Second, time.Millisecond)
	fail.Store(true)
	r.Wake()
	require.Eventually(t, func() bool { return !r.Ready() }, time.Second, time.Millisecond)
	closeRuntime(t, r)
	require.False(t, r.Ready())
	require.ErrorIs(t, r.Start(context.Background()), ErrUnavailable)
}
func TestBoundedProbeTimeoutCannotMarkReady(t *testing.T) {
	r, repo, _ := fixture()
	r.probeTimeout = time.Millisecond
	r.probe = func(ctx context.Context) error { <-ctx.Done(); return nil }
	r.cycle(context.Background())
	require.False(t, r.healthy.Load())
	require.Zero(t, repo.calls.Load())
}
func TestReconcileQueuesOnlyUnclaimedWithFreshBrokerTaskIDs(t *testing.T) {
	r, repo, queue := fixture()
	id := uuid.NewString()
	now := time.Now()
	base := types.CareerInterviewRunRecord{ID: id, Status: "queued", DeadlineAt: now.Add(time.Minute)}
	repo.runs = []types.CareerInterviewRunRecord{base}
	for _, status := range []string{"running", "unknown", "timed_out", "failed", "cancelled", "succeeded"} {
		v := base
		v.ID = uuid.NewString()
		v.Status = status
		repo.runs = append(repo.runs, v)
	}
	for i := 0; i < 4; i++ {
		v := base
		v.ID = uuid.NewString()
		switch i {
		case 0:
			v.SendConsumedAt = &now
		case 1:
			v.DeliveryMayHaveOccurred = true
		case 2:
			v.LeaseToken = uuid.NewString()
		case 3:
			v.DeadlineAt = now.Add(-time.Second)
		}
		repo.runs = append(repo.runs, v)
	}
	queue.err = asynq.ErrTaskIDConflict
	require.NoError(t, r.reconcile(context.Background()))
	require.NoError(t, r.reconcile(context.Background()))
	records := queue.snapshot()
	require.Len(t, records, 2)
	for _, record := range records {
		require.Equal(t, string(taskPayload(id)), record.payload)
		require.Equal(t, types.TypeCareerInterviewGeneration, record.kind)
		options := map[asynq.OptionType]any{}
		for _, o := range record.opts {
			options[o.Type()] = o.Value()
		}
		require.NotContains(t, options, asynq.TaskIDOpt, "a broker archive must not reserve the business run's next dispatch ID")
		require.Equal(t, types.QueueDefault, options[asynq.QueueOpt])
		require.Equal(t, 0, options[asynq.MaxRetryOpt])
		require.Equal(t, time.Duration(0), options[asynq.RetentionOpt])
		require.Equal(t, 35*time.Second, options[asynq.TimeoutOpt])
	}
}
func TestHandleCanonicalOnlyAndAcksBusyUnknownWithoutRetry(t *testing.T) {
	r, _, _ := fixture()
	var calls atomic.Int32
	r.worker = runFunc(func(context.Context, string) error { calls.Add(1); return careerinterviewworker.ErrBusy })
	startReady(t, r)
	defer closeRuntime(t, r)
	id := uuid.NewString()
	for _, payload := range []string{`{"run_id":"` + id + `","owner":"alice"}`, `{"run_id":"` + id + `","run_id":"` + id + `"}`, ` {"run_id":"` + id + `"}`, `{"run_id":null}`, `{"run_id":"not-uuid"}`} {
		require.NoError(t, r.Handle(context.Background(), asynq.NewTask(types.TypeCareerInterviewGeneration, []byte(payload))))
	}
	require.Zero(t, calls.Load())
	require.NoError(t, r.Handle(context.Background(), asynq.NewTask(types.TypeCareerInterviewGeneration, taskPayload(id))))
	require.Equal(t, int32(1), calls.Load())
	r.worker = runFunc(func(context.Context, string) error { calls.Add(1); return careerinterviewworker.ErrUncertain })
	require.NoError(t, r.Handle(context.Background(), asynq.NewTask(types.TypeCareerInterviewGeneration, taskPayload(id))))
	require.Equal(t, int32(2), calls.Load())
}
func TestStopCancelsInFlightAndPreventsNewExecution(t *testing.T) {
	r, _, _ := fixture()
	entered := make(chan struct{})
	exited := make(chan struct{})
	r.worker = runFunc(func(ctx context.Context, _ string) error {
		close(entered)
		<-ctx.Done()
		close(exited)
		return careerinterviewworker.ErrUncertain
	})
	startReady(t, r)
	finished := make(chan struct{})
	task := asynq.NewTask(types.TypeCareerInterviewGeneration, taskPayload(uuid.NewString()))
	go func() { _ = r.Handle(context.Background(), task); close(finished) }()
	<-entered
	closeRuntime(t, r)
	<-exited
	<-finished
	require.False(t, r.Ready())
	require.NoError(t, r.Handle(context.Background(), task))
}
