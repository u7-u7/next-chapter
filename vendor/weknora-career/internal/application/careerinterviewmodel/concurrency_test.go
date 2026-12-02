package careerinterviewmodel

import (
	"context"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"sync"
	"sync/atomic"
	"testing"
)

// Separate immutable/atomic doubles: the ordinary sequential fixture counters
// would themselves race and obscure the permit's concurrency guarantee.
type concurrentModels struct {
	interfaces.ModelService
	model *types.Model
}

func (m *concurrentModels) GetModelByID(context.Context, string) (*types.Model, error) {
	return m.model, nil
}

type concurrentChat struct {
	baseChat
	calls atomic.Int32
}

func (c *concurrentChat) Chat(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
	c.calls.Add(1)
	return &types.ChatResponse{FinishReason: "stop", Content: `{"text":"具体职责？","source_references":[{"source_id":"resume","start":0,"end":2,"quote":"参与"}],"answer_references":[]}`}, nil
}
func TestCopiedPermitConcurrentRaceAllowsExactlyOneSend(t *testing.T) {
	ctx, p, original, _, _, permit := fixture(t)
	models := &concurrentModels{model: original.model}
	client := &concurrentChat{}
	g := New(models, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
	g.factory = func(*careermodelsnapshot.Snapshot, types.CareerScope, string) (chat.Chat, error) { return client, nil }
	var fences atomic.Int32
	permit.fence = func(context.Context, Binding) error { fences.Add(1); return nil }
	const contenders = 24
	start := make(chan struct{})
	results := make(chan error, contenders)
	var wg sync.WaitGroup
	for i := 0; i < contenders; i++ {
		copied := permit
		wg.Add(1)
		go func() { defer wg.Done(); <-start; _, err := g.Generate(ctx, "configured", p, copied); results <- err }()
	}
	close(start)
	wg.Wait()
	close(results)
	successes, denied := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, Forbidden)
			denied++
		}
	}
	require.Equal(t, 1, successes)
	require.Equal(t, contenders-1, denied)
	require.Equal(t, int32(1), client.calls.Load())
	require.Equal(t, int32(1), fences.Load())
}
