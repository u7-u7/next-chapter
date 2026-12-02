package service

import (
	"context"
	"time"
)

// Both direct answers and research turns use the same bounded cancellation
// monitor. The caller supplies its own complete persisted-send fence.
func watchCareerSend(ctx context.Context, check func(context.Context) error, cancel context.CancelFunc, done chan<- struct{}) {
	defer close(done)
	defer func() {
		if recover() != nil {
			cancel()
		}
	}()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			bounded, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			e := check(bounded)
			stop()
			if e != nil {
				cancel()
				return
			}
		}
	}
}
