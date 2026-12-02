package careeropenviking

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func selectedBinding() SelectedBinding {
	return SelectedBinding{RunID: uuid.NewString(), CaseID: uuid.NewString(), RecipientDigest: strings.Repeat("a", 64), PayloadDigest: strings.Repeat("b", 64), ProtocolVersion: types.CareerEvaluationRunProtocol, DeadlineAt: time.Now().Add(time.Second)}
}
func TestSelectedDisclosureMatchesActualWireAndDoesNotDiscloseKey(t *testing.T) {
	request, e := DescribeSelected(testScope, []Ref{testRef}, "SYNTHETIC <query> 😀", 1)
	require.NoError(t, e)
	expected, e := json.Marshal(request.Body)
	require.NoError(t, e)
	calls := 0
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		actual, e := io.ReadAll(r.Body)
		require.NoError(t, e)
		require.Equal(t, string(expected), string(actual))
		require.Equal(t, request.Method, r.Method)
		require.Equal(t, request.Path, r.URL.Path)
		require.Equal(t, request.Account, r.Header.Get("X-OpenViking-Account"))
		require.Equal(t, request.User, r.Header.Get("X-OpenViking-User"))
		require.Equal(t, request.Role, r.Header.Get("X-OpenViking-Role"))
		reply(w, map[string]any{"memories": []any{}})
	})
	raw, e := json.Marshal(request)
	require.NoError(t, e)
	require.NotContains(t, string(raw), testKey)
	require.NotContains(t, string(raw), "synthetic-owner")
	binding := selectedBinding()
	permit := TrustedSelectedPermit(testScope, *request, SelectedRequestDigest(*request), binding, true)
	out, e := SendSelected(context.Background(), c, testScope, []Ref{testRef}, request.Body.Query, 1, binding, permit)
	require.NoError(t, e)
	require.Empty(t, out)
	_, e = SendSelected(context.Background(), c, testScope, []Ref{testRef}, request.Body.Query, 1, binding, permit)
	require.ErrorIs(t, e, ErrUnauthorized)
	require.Equal(t, 1, calls)
}

type selectedCounter struct{ calls atomic.Int32 }

func (c *selectedCounter) FindSelected(context.Context, types.CareerScope, []Ref, string, int) ([]Candidate, error) {
	c.calls.Add(1)
	return []Candidate{}, ErrUnavailable
}
func TestSelectedPermitBindsWholeRunAndDoesNotRetryUnknown(t *testing.T) {
	request, e := DescribeSelected(testScope, []Ref{testRef}, "SYNTHETIC query", 1)
	require.NoError(t, e)
	for _, change := range []func(*SelectedBinding){func(b *SelectedBinding) { b.RunID = uuid.NewString() }, func(b *SelectedBinding) { b.CaseID = uuid.NewString() }, func(b *SelectedBinding) { b.RecipientDigest = strings.Repeat("c", 64) }, func(b *SelectedBinding) { b.PayloadDigest = strings.Repeat("c", 64) }, func(b *SelectedBinding) { b.ProtocolVersion = "other" }, func(b *SelectedBinding) { b.DeadlineAt = b.DeadlineAt.Add(time.Second) }} {
		binding := selectedBinding()
		permit := TrustedSelectedPermit(testScope, *request, SelectedRequestDigest(*request), binding, true)
		other := binding
		change(&other)
		remote := &selectedCounter{}
		_, e := SendSelected(context.Background(), remote, testScope, []Ref{testRef}, request.Body.Query, 1, other, permit)
		require.ErrorIs(t, e, ErrUnauthorized)
		require.Zero(t, remote.calls.Load())
	}
	remote := &selectedCounter{}
	binding := selectedBinding()
	permit := TrustedSelectedPermit(testScope, *request, SelectedRequestDigest(*request), binding, true)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = SendSelected(context.Background(), remote, testScope, []Ref{testRef}, request.Body.Query, 1, binding, permit)
		}()
	}
	wg.Wait()
	require.EqualValues(t, 1, remote.calls.Load(), "unknown transport failure never replenishes the permit")
}
func TestSelectedPermitRejectsInvalidConsentScopeAndRequestWithoutIO(t *testing.T) {
	request, e := DescribeSelected(testScope, []Ref{testRef}, "SYNTHETIC query", 1)
	require.NoError(t, e)
	binding := selectedBinding()
	remote := &selectedCounter{}
	for _, consumed := range []bool{false, true} {
		digest := SelectedRequestDigest(*request)
		if consumed {
			digest = strings.Repeat("0", 64)
		}
		permit := TrustedSelectedPermit(testScope, *request, digest, binding, consumed)
		_, e = SendSelected(context.Background(), remote, testScope, []Ref{testRef}, request.Body.Query, 1, binding, permit)
		require.Error(t, e)
	}
	permit := TrustedSelectedPermit(testScope, *request, SelectedRequestDigest(*request), binding, true)
	_, e = SendSelected(context.Background(), remote, testScope, []Ref{testRef}, "changed query", 1, binding, permit)
	require.Error(t, e)
	other := testScope
	other.TenantID++
	_, e = SendSelected(context.Background(), remote, other, []Ref{testRef}, request.Body.Query, 1, binding, permit)
	require.Error(t, e)
	raw, e := json.Marshal(permit)
	require.NoError(t, e)
	require.JSONEq(t, "{}", string(raw))
	require.Zero(t, remote.calls.Load())
}
