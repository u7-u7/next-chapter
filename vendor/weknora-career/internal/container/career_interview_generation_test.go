package container

import (
	"context"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewruntime"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/router"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"sync/atomic"
	"testing"
	"time"
)

type interviewGenerationWiringSessions struct {
	interfaces.CareerInterviewRepository
}

func TestCareerInterviewGenerationConstructorsStayDisabledWithoutNativeQueue(t *testing.T) {
	c := dig.New()
	require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
	require.NoError(t, c.Provide(func() interfaces.CareerInterviewRepository { return &interviewGenerationWiringSessions{} }))
	require.NoError(t, c.Provide(func() interfaces.ModelService { return &generationWiringModels{} }))
	require.NoError(t, c.Provide(func() interfaces.CareerRepository { return &generationWiringMembers{} }))
	require.NoError(t, c.Provide(func() *config.Config { return &config.Config{} }))
	require.NoError(t, c.Provide(func() interfaces.TaskEnqueuer { return router.NewSyncTaskExecutor() }))
	registerCareerCredentials(c)
	require.NoError(t, c.Decorate(func(interfaces.CareerCredentialRepository) interfaces.CareerCredentialRepository {
		return &generationWiringCredentials{}
	}))
	registerCareerInterviewGeneration(c)
	require.NoError(t, c.Invoke(func(h *handler.CareerInterviewGenerationHandler, s interfaces.CareerInterviewGenerationService, cfg careerinterviewmodel.Config) {
		require.NotNil(t, h)
		require.NotNil(t, s)
		require.False(t, cfg.Enabled)
		require.Empty(t, cfg.AllowedModelIDs)
	}))
	require.Error(t, c.Invoke(func(*careerinterviewmodel.Generator) {}))
}

func TestCareerInterviewGenerationLiteRuntimeStaysUnreadyEvenWithExplicitPolicy(t *testing.T) {
	cfg := &config.Config{CareerInterviewGeneration: &config.CareerInterviewGenerationConfig{Enabled: true, AllowedModelIDs: []string{"synthetic"}}}
	runtime := provideCareerInterviewRuntime(careerInterviewRuntimeParams{Repo: &interviewGenerationWiringRuns{}, Models: service.NewCareerPrivateModels(&generationWiringModels{}, &generationWiringCredentials{}), Config: cfg, Queue: router.NewSyncTaskExecutor()})
	require.False(t, runtime.ModelConfig().Enabled)
	require.False(t, runtime.Ready())
	require.NoError(t, runtime.Start(context.Background()))
	require.False(t, runtime.Ready())
	require.NoError(t, runtime.Stop(context.Background()))
	policy := provideCareerInterviewGenerationConfig(cfg)
	require.True(t, policy.Enabled, "service exposes dispatcher_unavailable, not config disabled")
}

type interviewGenerationWiringRuns struct {
	interfaces.CareerInterviewGenerationRepository
}

func TestCareerInterviewGenerationLifecycleDisabledIsSafeAndBounded(t *testing.T) {
	runtime := careerinterviewruntime.New(nil, nil, nil, nil, nil)
	cleaner := NewResourceCleaner()
	startCareerInterviewRuntime(runtime, cleaner)
	require.False(t, runtime.Ready())
	require.Empty(t, cleaner.Cleanup(context.Background()))
	require.Empty(t, cleaner.Cleanup(context.Background()))
}

type interviewDIQueue struct {
	native *asynq.Client
	probes atomic.Int32
}

func (q *interviewDIQueue) Client() *asynq.Client       { return q.native }
func (q *interviewDIQueue) Probe(context.Context) error { q.probes.Add(1); return nil }

type interviewDIRuns struct {
	interfaces.CareerInterviewGenerationRepository
}

func (*interviewDIRuns) Reconcile(context.Context, time.Time, int) ([]types.CareerInterviewRunRecord, error) {
	return []types.CareerInterviewRunRecord{}, nil
}

type interviewDIMembers struct{ interfaces.CareerRepository }

func (*interviewDIMembers) GetProfile(context.Context) (*types.CareerProfile, error) { return nil, nil }

type interviewDIModels struct{ interfaces.ModelService }

func (*interviewDIModels) GetModelByID(context.Context, string) (*types.Model, error) {
	return &types.Model{ID: "synthetic", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://example.invalid/v1"}}, nil
}
func TestCareerInterviewGenerationProductionDIRequiresMatchingNativeBundleAndLiveReady(t *testing.T) {
	for _, scenario := range []string{"off", "missing", "mismatch", "valid"} {
		t.Run(scenario, func(t *testing.T) {
			c := dig.New()
			cfg := &config.Config{CareerInterviewGeneration: &config.CareerInterviewGenerationConfig{Enabled: scenario != "off", AllowedModelIDs: []string{"synthetic"}}}
			// Clients are constructed but never dialled. The repository returns no work,
			// and only the trusted synthetic probe runs; this is NOT real Redis acceptance.
			pool := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
			t.Cleanup(func() { _ = pool.Close() })
			native := asynq.NewClientFromRedisClient(pool)
			bundle := &interviewDIQueue{native: native}
			queue := native
			if scenario == "mismatch" {
				other := redis.NewClient(&redis.Options{Addr: "127.0.0.1:2"})
				t.Cleanup(func() { _ = other.Close() })
				queue = asynq.NewClientFromRedisClient(other)
			}
			require.NoError(t, c.Provide(func() *config.Config { return cfg }))
			require.NoError(t, c.Provide(func() *gorm.DB { return &gorm.DB{} }))
			require.NoError(t, c.Provide(func() interfaces.CareerInterviewRepository { return &interviewGenerationWiringSessions{} }))
			require.NoError(t, c.Provide(func() interfaces.ModelService { return &interviewDIModels{} }))
			require.NoError(t, c.Provide(func() interfaces.CareerRepository { return &interviewDIMembers{} }))
			require.NoError(t, c.Provide(func() interfaces.TaskEnqueuer { return queue }))
			if scenario != "missing" {
				require.NoError(t, c.Provide(func() router.CareerAsyncQueue { return bundle }))
			}
			registerCareerCredentials(c)
			require.NoError(t, c.Decorate(func(interfaces.CareerCredentialRepository) interfaces.CareerCredentialRepository {
				return &generationWiringCredentials{}
			}))
			registerCareerInterviewGeneration(c)
			require.NoError(t, c.Decorate(func(interfaces.CareerInterviewGenerationRepository) interfaces.CareerInterviewGenerationRepository {
				return &interviewDIRuns{}
			}))
			ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
			ctx = types.WithCaller(ctx, types.Caller{TenantID: 11, UserID: "alice", Role: types.TenantRoleOwner})
			require.NoError(t, c.Invoke(func(runtime *careerinterviewruntime.Runtime, s interfaces.CareerInterviewGenerationService, h *handler.CareerInterviewGenerationHandler) {
				require.NotNil(t, h)
				require.False(t, runtime.Ready())
				require.Zero(t, bundle.probes.Load(), "constructor must not probe or launch goroutine")
				caps, e := s.Capabilities(ctx)
				require.NoError(t, e)
				require.False(t, caps.Available)
				if scenario == "off" {
					require.Equal(t, "disabled", caps.Reason)
				} else {
					require.Equal(t, "dispatcher_unavailable", caps.Reason)
				}
				require.NoError(t, runtime.Start(context.Background()))
				t.Cleanup(func() {
					stop, cancel := context.WithTimeout(context.Background(), time.Second)
					defer cancel()
					require.NoError(t, runtime.Stop(stop))
				})
				if scenario == "valid" {
					require.Eventually(t, runtime.Ready, time.Second, time.Millisecond)
					caps, e = s.Capabilities(ctx)
					require.NoError(t, e)
					require.True(t, caps.Available)
					require.Len(t, caps.Models, 1)
					require.Greater(t, bundle.probes.Load(), int32(0))
				} else {
					require.False(t, runtime.Ready())
					require.Zero(t, bundle.probes.Load())
				}
				stop, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				require.NoError(t, runtime.Stop(stop))
				caps, e = s.Capabilities(ctx)
				require.NoError(t, e)
				require.False(t, caps.Available)
			}))
		})
	}
}
