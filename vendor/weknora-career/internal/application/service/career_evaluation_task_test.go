package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
)

type evaluationTaskQueue struct {
	task  *asynq.Task
	calls int
	err   error
}

func (q *evaluationTaskQueue) Enqueue(task *asynq.Task, _ ...asynq.Option) (*asynq.TaskInfo, error) {
	q.task, q.calls = task, q.calls+1
	return nil, q.err
}

func TestCareerEvaluationTaskOnlyCanonicalRunIdentity(t *testing.T) {
	q := &evaluationTaskQueue{}
	enqueue := EnqueueCareerEvaluationRun(q)
	id := "00000000-0000-4000-8000-000000000001"
	require.NoError(t, enqueue(context.Background(), id))
	require.Equal(t, types.TypeCareerEvaluationRun, q.task.Type())
	require.Equal(t, `{"run_id":"`+id+`"}`, string(q.task.Payload()))
	for _, id := range []string{"", "00000000-0000-0000-0000-000000000000", "question-with-private-text"} {
		require.Error(t, enqueue(context.Background(), id))
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	require.Error(t, enqueue(cancelled, id))
	require.Equal(t, 1, q.calls)
	q.err = asynq.ErrTaskIDConflict
	require.NoError(t, enqueue(context.Background(), id))
	q.err = errors.New("SYNTHETIC_PRIVATE backend details")
	err := enqueue(context.Background(), id)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "SYNTHETIC_PRIVATE")
	require.Nil(t, EnqueueCareerEvaluationRun(nil))
}

func TestCareerEvaluationTaskRejectsForgedQueuePayloadAndPrincipal(t *testing.T) {
	s := &CareerEvaluationRunService{}
	for _, raw := range []string{
		`{}`, `null`, `{"run_id":"not-a-uuid"}`,
		`{"run_id":"00000000-0000-4000-8000-000000000001","owner":"alice"}`,
		`{ "run_id":"00000000-0000-4000-8000-000000000001" }`,
		`{"run_id":"00000000-0000-4000-8000-000000000001","run_id":"00000000-0000-4000-8000-000000000001"}`,
	} {
		err := s.HandleTask(context.Background(), asynq.NewTask(types.TypeCareerEvaluationRun, []byte(raw)))
		require.Error(t, err)
	}
	ctx := types.WithPrincipal(context.Background(), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	err := s.HandleTask(ctx, asynq.NewTask(types.TypeCareerEvaluationRun, []byte(`{"run_id":"00000000-0000-4000-8000-000000000001"}`)))
	require.Error(t, err)
}
