package router

import (
	"context"
	"errors"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"net"
	"testing"
	"time"
)

type careerQueueRedisDouble struct {
	redis.UniversalClient
	pings, closes int
	pingErr       error
	contexts      []context.Context
}

func (r *careerQueueRedisDouble) Ping(ctx context.Context) *redis.StatusCmd {
	r.pings++
	r.contexts = append(r.contexts, ctx)
	return redis.NewStatusResult("PONG", r.pingErr)
}
func (r *careerQueueRedisDouble) Close() error { r.closes++; return nil }
func TestCareerAsyncQueueBundleSamePoolHealthAndSingleOwnerClose(t *testing.T) {
	pool := &careerQueueRedisDouble{}
	bundle, e := newCareerAsyncQueueBundle(pool)
	require.NoError(t, e)
	require.NotNil(t, bundle.Client())
	require.Same(t, pool, bundle.redis)
	require.Equal(t, 1, pool.pings)
	_, deadline := pool.contexts[0].Deadline()
	require.True(t, deadline)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	require.NoError(t, bundle.Probe(ctx))
	require.Equal(t, 2, pool.pings)
	require.Equal(t, ctx, pool.contexts[1])
	require.Error(t, bundle.Client().Close(), "Asynq explicitly refuses to close externally owned Redis")
	require.Zero(t, pool.closes, "Asynq must not own the shared pool")
	require.NoError(t, bundle.Close())
	require.NoError(t, bundle.Close())
	require.Equal(t, 1, pool.closes)
}
func TestCareerAsyncQueueBundleHealthFailureClosesAndSanitizes(t *testing.T) {
	pool := &careerQueueRedisDouble{pingErr: errors.New("synthetic password and address must not escape")}
	bundle, e := newCareerAsyncQueueBundle(pool)
	require.Nil(t, bundle)
	require.ErrorIs(t, e, errCareerQueueUnavailable)
	require.NotContains(t, e.Error(), "password")
	require.Equal(t, 1, pool.closes)
	pool = &careerQueueRedisDouble{}
	bundle, e = newCareerAsyncQueueBundle(pool)
	require.NoError(t, e)
	defer bundle.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, bundle.Probe(ctx), errCareerQueueUnavailable)
	require.Equal(t, 1, pool.pings)
}
func TestCareerAsyncQueueBundleUsesNativeOptionsWithoutConnecting(t *testing.T) {
	t.Setenv("REDIS_ADDR", "synthetic.invalid:1234")
	t.Setenv("REDIS_DB", "7")
	t.Setenv("REDIS_USERNAME", "synthetic-user")
	t.Setenv("REDIS_PASSWORD", "synthetic-password")
	t.Setenv("WEKNORA_REDIS_OP_TIMEOUT_MS", "750")
	opt := getAsynqRedisClientOpt()
	pool := redis.NewClient(careerAsyncRedisOptions(opt))
	defer pool.Close()
	actual := pool.Options()
	require.True(t, actual.ContextTimeoutEnabled)
	require.Equal(t, opt.Addr, actual.Addr)
	require.Equal(t, opt.DB, actual.DB)
	require.Equal(t, opt.Username, actual.Username)
	require.Equal(t, opt.Password, actual.Password)
	require.Equal(t, opt.ReadTimeout, actual.ReadTimeout)
	require.Equal(t, opt.WriteTimeout, actual.WriteTimeout)
	require.Equal(t, opt.TLSConfig, actual.TLSConfig)
	// Constructing redis/asynq objects alone does not issue Ping; no fake host is dialled.
}

// A real loopback socket receives the RESP handshake but deliberately never
// replies. ReadTimeout is much longer than ctx so passing requires the actual
// socket IO deadline, not an outer goroutine timeout or a naturally short read.
func TestCareerAsyncQueueRealSocketHonorsProbeContextDeadline(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	release := make(chan struct{})
	received := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, e := listener.Accept()
		if e != nil {
			return
		}
		defer conn.Close()
		var one [1]byte
		if _, e = conn.Read(one[:]); e == nil {
			close(received)
		}
		<-release
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		close(release)
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("loopback fixture did not stop")
		}
	})
	native := &asynq.RedisClientOpt{Addr: listener.Addr().String(), DialTimeout: 5 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, PoolSize: 1}
	pool := redis.NewClient(careerAsyncRedisOptions(native))
	t.Cleanup(func() { _ = pool.Close() })
	require.True(t, pool.Options().ContextTimeoutEnabled)
	require.Equal(t, 5*time.Second, pool.Options().ReadTimeout)
	// Bypass only the factory's startup Ping to target the exact runtime Probe
	// method under a shorter caller deadline while keeping its same real pool.
	bundle := &CareerAsyncQueueBundle{redis: pool, client: asynq.NewClientFromRedisClient(pool)}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = bundle.Probe(ctx)
	elapsed := time.Since(start)
	require.ErrorIs(t, err, errCareerQueueUnavailable)
	select {
	case <-ctx.Done():
	case <-time.After(200 * time.Millisecond):
		t.Fatal("caller deadline did not expire")
	}
	require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
	require.Greater(t, elapsed, 50*time.Millisecond, "must stall on socket IO, not fail immediately")
	require.Less(t, elapsed, 2*time.Second, "5s read timeout must not override 150ms context")
	select {
	case <-received:
	default:
		t.Fatal("test never exercised real RESP socket IO")
	}
}
