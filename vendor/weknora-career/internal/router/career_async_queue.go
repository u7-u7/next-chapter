package router

import (
	"context"
	"errors"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
	"sync"
	"sync/atomic"
	"time"
)

var errCareerQueueUnavailable = errors.New("native task queue unavailable")

// CareerAsyncQueueBundle owns exactly one Redis pool shared by the native queue
// and its context-aware health probe. Asynq does NOT own or close this pool.
// The legacy NewAsyncqClient remains unchanged for external callers.
// CareerAsyncQueue is a trusted DI seam. Production supplies only the bundle
// below; tests may use a same-pointer fake probe without a network service.
type CareerAsyncQueue interface {
	Client() *asynq.Client
	Probe(context.Context) error
}

type CareerAsyncQueueBundle struct {
	client   *asynq.Client
	redis    redis.UniversalClient
	once     sync.Once
	closed   atomic.Bool
	closeErr error
}

func NewCareerAsyncQueueBundle() (*CareerAsyncQueueBundle, error) {
	// Preserve native Redis address/DB/TLS/auth/read/write timeout options exactly.
	client := redis.NewClient(careerAsyncRedisOptions(getAsynqRedisClientOpt()))
	return newCareerAsyncQueueBundle(client)
}

// Match all native Asynq RedisClientOpt mappings, with the explicit addition
// required for actual IO to honor runtime probe/enqueue context deadlines.
// Asynq v0.26 MakeRedisClient omits this flag; go-redis otherwise substitutes
// context.Background inside socket WithReader/WithWriter despite Ping(ctx).
func careerAsyncRedisOptions(opt *asynq.RedisClientOpt) *redis.Options {
	return &redis.Options{Network: opt.Network, Addr: opt.Addr, Username: opt.Username, Password: opt.Password, DB: opt.DB, DialTimeout: opt.DialTimeout, ReadTimeout: opt.ReadTimeout, WriteTimeout: opt.WriteTimeout, PoolSize: opt.PoolSize, TLSConfig: opt.TLSConfig, ContextTimeoutEnabled: true}
}

func newCareerAsyncQueueBundle(client redis.UniversalClient) (*CareerAsyncQueueBundle, error) {
	if client == nil {
		return nil, errCareerQueueUnavailable
	}
	b := &CareerAsyncQueueBundle{redis: client, client: asynq.NewClientFromRedisClient(client)}
	// Preserve the native factory's fail-fast startup health check. Unlike the
	// runtime New, this existing queue-factory responsibility performs a Ping.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if b.Probe(ctx) != nil {
		_ = b.Close()
		return nil, errCareerQueueUnavailable
	}
	return b, nil
}
func (b *CareerAsyncQueueBundle) Client() *asynq.Client {
	if b == nil {
		return nil
	}
	return b.client
}
func (b *CareerAsyncQueueBundle) Probe(ctx context.Context) error {
	if b == nil || b.redis == nil || b.closed.Load() || ctx == nil || ctx.Err() != nil {
		return errCareerQueueUnavailable
	}
	if err := b.redis.Ping(ctx).Err(); err != nil || ctx.Err() != nil {
		return errCareerQueueUnavailable
	}
	return nil
}
func (b *CareerAsyncQueueBundle) Close() error {
	if b == nil {
		return nil
	}
	b.once.Do(func() {
		b.closed.Store(true)
		if b.redis != nil && b.redis.Close() != nil {
			b.closeErr = errCareerQueueUnavailable
		}
	})
	return b.closeErr
}
