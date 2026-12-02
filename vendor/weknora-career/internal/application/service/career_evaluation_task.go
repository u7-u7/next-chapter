package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
)

type careerEvaluationTaskPayload struct {
	RunID string `json:"run_id"`
}

func evaluationTaskID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && id.String() == value
}

// Durable PostgreSQL state decides which unsent steps may resume. Redis cannot
// authorize retransmission, and task payloads never contain private questions.
func EnqueueCareerEvaluationRun(queue interfaces.TaskEnqueuer) func(context.Context, string) error {
	if queue == nil {
		return nil
	}
	return func(ctx context.Context, id string) error {
		if ctx == nil || ctx.Err() != nil || !evaluationTaskID(id) {
			return errors.New("private evaluation enqueue unavailable")
		}
		payload, err := json.Marshal(careerEvaluationTaskPayload{RunID: id})
		if err != nil {
			return errors.New("private evaluation enqueue unavailable")
		}
		_, err = queue.Enqueue(asynq.NewTask(types.TypeCareerEvaluationRun, payload),
			asynq.Queue(types.QueueDefault), asynq.TaskID("career-evaluation-"+id),
			asynq.MaxRetry(0), asynq.Timeout(30*time.Minute), asynq.Retention(0))
		if errors.Is(err, asynq.ErrTaskIDConflict) || errors.Is(err, asynq.ErrDuplicateTask) {
			return nil
		}
		if err != nil {
			return errors.New("private evaluation enqueue unavailable")
		}
		return nil
	}
}

func (s *CareerEvaluationRunService) HandleTask(ctx context.Context, task *asynq.Task) error {
	if s == nil || !generationWorkerContext(ctx) || task == nil || task.Type() != types.TypeCareerEvaluationRun || len(task.Payload()) > 64 {
		return errors.New("invalid private evaluation task")
	}
	var payload careerEvaluationTaskPayload
	if json.Unmarshal(task.Payload(), &payload) != nil || !evaluationTaskID(payload.RunID) {
		return errors.New("invalid private evaluation task")
	}
	canonical, err := json.Marshal(payload)
	if err != nil || !bytes.Equal(canonical, task.Payload()) {
		return errors.New("invalid private evaluation task")
	}
	return s.Handle(ctx, payload.RunID)
}
