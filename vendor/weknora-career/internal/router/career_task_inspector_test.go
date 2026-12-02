package router

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

func careerInspectorFixture(t *testing.T) (*asynqTaskInspector, *asynq.Client) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return &asynqTaskInspector{inspector: asynq.NewInspectorFromRedisClient(client), redis: client}, asynq.NewClientFromRedisClient(client)
}
func enqueueCareerInspectorTask(t *testing.T, client *asynq.Client, id string, private bool, options ...asynq.Option) {
	t.Helper()
	taskType := types.TypeDocumentProcess
	if private {
		taskType = types.TypeCareerExtraction
	}
	opts := append([]asynq.Option{asynq.Queue(types.QueueDefault), asynq.TaskID(id)}, options...)
	if _, err := client.Enqueue(asynq.NewTask(taskType, []byte(`{"run_id":"synthetic-private-run"}`)), opts...); err != nil {
		t.Fatal(err)
	}
}
func TestCareerRuntimeInspectorDoesNotProjectOrMutatePrivateTasks(t *testing.T) {
	ctx := context.Background()
	inspector, client := careerInspectorFixture(t)
	enqueueCareerInspectorTask(t, client, "private-dispatch", true, asynq.ProcessIn(time.Hour))
	if task, _, err := inspector.GetRuntimeTask(ctx, types.QueueDefault, "private-dispatch"); task != nil || !errors.Is(err, asynq.ErrTaskNotFound) {
		t.Fatalf("private get: task=%v err=%v", task, err)
	}
	for _, action := range []func(context.Context, string, string) (bool, error){inspector.RunRuntimeTask, inspector.DeleteRuntimeTask, inspector.ForceDeleteRuntimeTask} {
		if _, err := action(ctx, types.QueueDefault, "private-dispatch"); !errors.Is(err, asynq.ErrTaskNotFound) {
			t.Fatalf("private action returned %v", err)
		}
	}
	raw, err := inspector.inspector.GetTaskInfo(types.QueueDefault, "private-dispatch")
	if err != nil || raw.State != asynq.TaskStateScheduled {
		t.Fatalf("private dispatch mutated: %v %v", raw, err)
	}
	for _, taskType := range []string{types.TypeCareerExtraction, types.TypeCareerEvaluationRun} {
		for _, state := range []asynq.TaskState{asynq.TaskStatePending, asynq.TaskStateActive, asynq.TaskStateRetry, asynq.TaskStateArchived, asynq.TaskStateCompleted} {
			if _, err := projectRuntimeTask(&asynq.TaskInfo{Type: taskType, State: state, LastErr: "private-error"}, runtimeWorkerMetadata{}); !errors.Is(err, asynq.ErrTaskNotFound) {
				t.Fatalf("state %v: %v", state, err)
			}
		}
	}
}
func TestCareerRuntimeInspectorPaginationHidesPrivateIDsAndLookahead(t *testing.T) {
	ctx := context.Background()
	inspector, client := careerInspectorFixture(t)
	// Queue order is newest first; private IDs occur before, between and after visible tasks.
	for _, entry := range []struct {
		id      string
		private bool
	}{{"private-old", true}, {"public-old", false}, {"private-middle", true}, {"public-new", false}, {"private-new", true}} {
		enqueueCareerInspectorTask(t, client, entry.id, entry.private)
	}
	first, _, err := inspector.ListRuntimeTasks(ctx, types.QueueDefault, types.RuntimeTaskPending, "", 1)
	if err != nil || len(first.Tasks) != 1 || first.Tasks[0].ID != "public-new" || !first.HasMore {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	anchors, err := decodeRuntimeTaskCursor(first.NextCursor, types.QueueDefault, types.RuntimeTaskPending)
	if err != nil {
		t.Fatal(err)
	}
	for _, anchor := range anchors {
		if strings.HasPrefix(anchor, "private-") {
			t.Fatalf("cursor leaks private ID %q", anchor)
		}
	}
	second, _, err := inspector.ListRuntimeTasks(ctx, types.QueueDefault, types.RuntimeTaskPending, first.NextCursor, 1)
	if err != nil || len(second.Tasks) != 1 || second.Tasks[0].ID != "public-old" || second.HasMore || second.NextCursor != "" {
		t.Fatalf("second=%+v err=%v", second, err)
	}
	for _, id := range []string{"private-middle", "absent"} {
		cursor, _ := encodeRuntimeTaskCursor(types.QueueDefault, types.RuntimeTaskPending, []string{id})
		if _, _, err := inspector.ListRuntimeTasks(ctx, types.QueueDefault, types.RuntimeTaskPending, cursor, 1); !errors.Is(err, types.ErrExpiredRuntimeTaskCursor) {
			t.Fatalf("private/missing anchor differs: %s %v", id, err)
		}
	}
}
func TestCareerRuntimeInspectorAllPrivateIsEmptyNotMore(t *testing.T) {
	inspector, client := careerInspectorFixture(t)
	for _, id := range []string{"private-one", "private-two", "private-three"} {
		enqueueCareerInspectorTask(t, client, id, true)
	}
	page, supported, err := inspector.ListRuntimeTasks(context.Background(), types.QueueDefault, types.RuntimeTaskPending, "", 1)
	if err != nil || !supported || len(page.Tasks) != 0 || page.HasMore || page.NextCursor != "" {
		t.Fatalf("private page=%+v supported=%v err=%v", page, supported, err)
	}
}
