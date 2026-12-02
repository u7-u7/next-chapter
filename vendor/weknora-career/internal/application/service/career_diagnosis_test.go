package service

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	model "github.com/Tencent/WeKnora/internal/application/careerdiagnosismodel"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
)

type diagnosisUnclaimedRepository struct {
	interfaces.CareerDiagnosisRepository
	attempts atomic.Int32
}

func (r *diagnosisUnclaimedRepository) Claim(context.Context, string) (*types.CareerDiagnosisLease, error) {
	if r.attempts.Add(1) == 1 {
		return nil, types.ErrCareerDiagnosisUnavailable
	}
	return nil, nil
}

func TestCareerDiagnosisRedispatchAfterUnclaimedArchive(t *testing.T) {
	mr := miniredis.RunT(t)
	opt := asynq.RedisClientOpt{Addr: mr.Addr()}
	queue := asynq.NewClient(opt)
	t.Cleanup(func() { _ = queue.Close() })
	inspector := asynq.NewInspector(opt)
	t.Cleanup(func() { _ = inspector.Close() })
	repo := &diagnosisUnclaimedRepository{}
	s := NewCareerDiagnosisService(repo, nil, nil, queue, model.Config{Enabled: true})
	worker := asynq.NewServer(opt, asynq.Config{
		Concurrency: 1, Queues: map[string]int{types.QueueDefault: 1},
		TaskCheckInterval: 10 * time.Millisecond, ShutdownTimeout: time.Second,
		LogLevel: asynq.ErrorLevel,
	})
	require.NoError(t, worker.Start(asynq.HandlerFunc(s.Handle)))
	t.Cleanup(worker.Shutdown)
	id := uuid.NewString()
	require.NoError(t, s.enqueue(context.Background(), id))
	// Asynq retains failed MaxRetry(0) task IDs even with Retention(0).
	// A transient failure before Claim must not block later database recovery.
	require.Eventually(t, func() bool {
		info, err := inspector.GetQueueInfo(types.QueueDefault)
		return err == nil && info.Archived == 1 && repo.attempts.Load() == 1
	}, 3*time.Second, 10*time.Millisecond)
	require.NoError(t, s.enqueue(context.Background(), id))
	require.Eventually(t, func() bool { return repo.attempts.Load() == 2 }, 3*time.Second, 10*time.Millisecond)
}

type diagnosisPanicRepository struct {
	interfaces.CareerDiagnosisRepository
	where string
	lease *types.CareerDiagnosisLease
}

func (r diagnosisPanicRepository) Claim(context.Context, string) (*types.CareerDiagnosisLease, error) {
	if r.where == "claim" {
		panic("SYNTHETIC_PRIVATE_CLAIM_DRIVER_VALUE")
	}
	return r.lease, nil
}
func (r diagnosisPanicRepository) Complete(context.Context, string, string, *types.CareerDiagnosisResult, string) error {
	panic("SYNTHETIC_PRIVATE_COMPLETION_DRIVER_VALUE")
}
func TestCareerDiagnosisWorkerContainsClaimAndCompletionPanics(t *testing.T) {
	for _, where := range []string{"claim", "completion"} {
		t.Run(where, func(t *testing.T) {
			id := uuid.NewString()
			deadline := time.Now().Add(time.Minute)
			lease := &types.CareerDiagnosisLease{Call: &types.CareerDiagnosisCallRecord{ID: id, DeadlineAt: &deadline}, Report: &types.CareerDiagnosisRecord{TenantID: 0, SubjectID: ""}, Token: uuid.NewString()}
			repo := diagnosisPanicRepository{where: where, lease: lease}
			s := NewCareerDiagnosisService(repo, nil, nil, nil, model.Config{Enabled: true})
			payload, _ := json.Marshal(struct {
				CallID string `json:"call_id"`
			}{id})
			e := s.Handle(context.Background(), asynq.NewTask(types.TypeCareerDiagnosis, payload))
			require.ErrorIs(t, e, types.ErrCareerDiagnosisUnavailable)
			require.False(t, strings.Contains(e.Error(), "SYNTHETIC_PRIVATE"))
			stop, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			require.NoError(t, s.Shutdown(stop))
		})
	}
}
func TestCareerDiagnosisWorkerRejectsNonCanonicalQueueInput(t *testing.T) {
	s := NewCareerDiagnosisService(nil, nil, nil, nil, model.Config{})
	id := uuid.NewString()
	for _, payload := range []string{`{"call_id":"` + id + `","owner":"alice"}`, `{"call_id":"` + id + `","call_id":"` + id + `"}`, `{"call_id":"` + strings.ToUpper(id) + `"}`, `{"call_id":null}`} {
		require.Error(t, s.Handle(context.Background(), asynq.NewTask(types.TypeCareerDiagnosis, []byte(payload))))
	}
	require.Error(t, s.Handle(context.Background(), nil))
	require.Error(t, s.Handle(context.Background(), asynq.NewTask("ordinary", []byte(`{}`))))
}
