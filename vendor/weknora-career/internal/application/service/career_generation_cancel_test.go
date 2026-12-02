package service

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"net/http"
	"testing"
	"time"
)

func TestCareerGenerationWorkerCancelsInFlightOnDurableFence(t *testing.T) {
	for _, scenario := range []string{"cancelled", "database_error", "panic"} {
		t.Run(scenario, func(t *testing.T) {
			w, r, _, task := generationFixture(t)
			w.watchInterval = 5 * time.Millisecond
			started := make(chan struct{})
			r.continueSend = func() (bool, error) {
				<-started
				switch scenario {
				case "database_error":
					return false, errors.New("PRIVATE_DB_ERROR")
				case "panic":
					panic("PRIVATE_PANIC")
				}
				return false, nil
			}
			old := api.HTTPClient
			defer func() { api.HTTPClient = old }()
			calls := 0
			api.HTTPClient = &http.Client{Transport: generationTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				close(started)
				select {
				case <-req.Context().Done():
					return nil, req.Context().Err()
				case <-time.After(3 * time.Second):
					return nil, errors.New("transport cancellation not observed")
				}
			})}
			before := time.Now()
			require.NoError(t, w.Handle(context.Background(), task))
			require.Less(t, time.Since(before), 2*time.Second)
			require.Equal(t, 1, calls)
			require.Len(t, r.completions, 1)
			require.Equal(t, types.CareerGenerationUnknown, r.completions[0].Status)
			require.NoError(t, w.Handle(context.Background(), task))
			require.Equal(t, 1, calls, "cancelled/uncertain delivery is never reissued")
		})
	}
}
