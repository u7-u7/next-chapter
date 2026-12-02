//go:build career_openviking

package careeropenviking

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// Run only against a separately provisioned official server with local synthetic
// model providers. This exercises real RAGFS/vector IO, not semantic quality or
// the still-pending repository consent/outbox/UI integration.
func TestOpenVikingNativeMemoryRoundTrip(t *testing.T) {
	address, key := os.Getenv("CAREER_OPENVIKING_TEST_URL"), os.Getenv("CAREER_OPENVIKING_TEST_KEY")
	if address == "" || key == "" {
		t.Fatal("explicit isolated OpenViking test configuration required")
	}
	c, e := New(address, key, 30*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	tenant := uint64(time.Now().UnixMicro())
	owner := "web_user:synthetic-ov-" + uuid.NewString()
	scopes := []types.CareerScope{{TenantID: tenant, SubjectID: owner}, {TenantID: tenant, SubjectID: owner + "-peer"}, {TenantID: tenant + 1, SubjectID: owner}}
	refs := make([]Ref, len(scopes))
	memories := make([]*types.CareerMemorySnapshot, len(scopes))
	for i, scope := range scopes {
		ref := Ref{MemoryID: uuid.NewString(), Revision: 2, Generation: uuid.NewString()}
		memory := confirmedMemory()
		memory.ID = ref.MemoryID
		memory.Content = "QAOV-" + uuid.NewString() + " 合成成长经验：核对边界与引用。😀é"
		refs[i], memories[i] = ref, memory
		// Even partially committed writes need cleanup; register before dispatch.
		t.Cleanup(func() {
			cleanup, done := context.WithTimeout(context.Background(), 30*time.Second)
			defer done()
			if e := c.Delete(cleanup, scope, ref); e != nil && !errors.Is(e, ErrNotFound) {
				t.Errorf("remote cleanup incomplete: %v", e)
			}
		})
		if e = c.Write(ctx, scope, ref, memory); e != nil {
			t.Fatalf("write scope %d: %v", i, e)
		}
		if e = c.Stat(ctx, scope, ref); e != nil {
			t.Fatalf("stat scope %d: %v", i, e)
		}
		found, e := c.Find(ctx, scope, memory.Content, 5)
		if e != nil || len(found) != 1 || found[0].Ref != ref {
			t.Fatalf("real vector search scope %d: count=%d err=%v", i, len(found), e)
		}
	}
	who, uri, _ := bound(scopes[0], refs[0])
	badKey, e := New(address, testKey+"-wrong", 5*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer badKey.Close()
	if _, e = badKey.Read(ctx, scopes[0], refs[0]); !errors.Is(e, ErrUnauthorized) {
		t.Fatalf("wrong deployment key accepted: %v", e)
	}
	for i := 1; i < len(scopes); i++ {
		other, _ := scopeIdentity(scopes[i])
		var content string
		e = c.call(ctx, other, http.MethodGet, "/api/v1/content/read", url.Values{"uri": {uri}}, nil, &content)
		if (!errors.Is(e, ErrNotFound) && !errors.Is(e, ErrUnauthorized)) || content != "" {
			t.Fatalf("private URI exposed to scope %d: %v", i, e)
		}
	}
	if e = c.Delete(ctx, scopes[0], refs[0]); e != nil {
		t.Fatal(e)
	}
	if _, e = c.Read(ctx, scopes[0], refs[0]); !errors.Is(e, ErrNotFound) {
		t.Fatalf("read after delete: %v", e)
	}
	if e = c.Stat(ctx, scopes[0], refs[0]); !errors.Is(e, ErrNotFound) {
		t.Fatalf("stat after delete: %v", e)
	}
	found, e := c.Find(ctx, scopes[0], memories[0].Content, 5)
	if e != nil || len(found) != 0 {
		t.Fatalf("stale vector after delete: count=%d err=%v", len(found), e)
	}
	for i := 1; i < len(scopes); i++ {
		content, err := c.Read(ctx, scopes[i], refs[i])
		if err != nil || content != memories[i].Content {
			t.Fatalf("deletion crossed scope %d: %v", i, err)
		}
	}
	// Parent semantics are a separate retention surface. Capture an explicit
	// failure if a successful visible read still contains this deleted canary.
	for _, path := range []string{"/api/v1/content/abstract", "/api/v1/content/overview"} {
		var summary string
		e = c.call(ctx, who, http.MethodGet, path, url.Values{"uri": {root(who)}}, nil, &summary)
		if e != nil && !errors.Is(e, ErrNotFound) {
			t.Fatalf("parent summary check: %v", e)
		}
		if strings.Contains(summary, strings.Fields(memories[0].Content)[0]) {
			t.Fatal("deleted canary remains in parent summary")
		}
	}
}

// Drop only the acknowledgement after the official service commits the write.
// Unlike a failing mock response, the remote original and vector really exist.
func TestOpenVikingNativeLostWriteAcknowledgement(t *testing.T) {
	address, key := os.Getenv("CAREER_OPENVIKING_TEST_URL"), os.Getenv("CAREER_OPENVIKING_TEST_KEY")
	direct, e := New(address, key, 30*time.Second)
	if e != nil {
		t.Fatal("explicit isolated OpenViking configuration required")
	}
	defer direct.Close()
	// Fail before any write if the explicit synthetic counter is unavailable.
	_ = nativeEmbeddingCount(t)
	proxy := nativeWriteForwarder(t, address, nil, true)
	lossy, e := New(proxy.server.URL, key, 30*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer lossy.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	scope := types.CareerScope{TenantID: uint64(time.Now().UnixMicro()), SubjectID: "web_user:synthetic-loss-" + uuid.NewString()}
	ref := Ref{MemoryID: uuid.NewString(), Revision: 2, Generation: uuid.NewString()}
	memory := confirmedMemory()
	memory.ID = ref.MemoryID
	memory.Content = "QAOV-" + uuid.NewString() + " 合成响应丢失核对：只读确认，不自动重发。"
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 30*time.Second)
		defer done()
		if err := direct.Delete(cleanup, scope, ref); err != nil && !errors.Is(err, ErrNotFound) {
			t.Errorf("lost-ack canary cleanup incomplete: %v", err)
		}
	})
	if e = lossy.Write(ctx, scope, ref, memory); !errors.Is(e, ErrUnavailable) {
		t.Fatalf("reply loss should remain unknown: %v", e)
	}
	if !proxy.dropped.Load() || proxy.writes.Load() != 1 {
		t.Fatalf("expected one committed write, actual forwards=%d", proxy.writes.Load())
	}
	before := nativeEmbeddingCount(t)
	observation, e := direct.Observe(ctx, scope, ref, digest(memory.Content))
	if e != nil || observation.ContentState != "matching" || observation.MetadataState != "present" || observation.RetrievalState != "visible" {
		t.Fatalf("read-only reconciliation failed: %+v %v", observation, e)
	}
	if nativeEmbeddingCount(t) != before {
		t.Fatal("observation issued an embedding request")
	}
	if proxy.writes.Load() != 1 {
		t.Fatal("reconciliation resent the write")
	}
	if e = direct.Delete(ctx, scope, ref); e != nil {
		t.Fatal(e)
	}
	before = nativeEmbeddingCount(t)
	observation, e = direct.Observe(ctx, scope, ref, digest(memory.Content))
	if e != nil || observation.ContentState != "absent" || observation.MetadataState != "absent" || observation.RetrievalState != "absent" {
		t.Fatalf("post-delete observation failed: %+v %v", observation, e)
	}
	if nativeEmbeddingCount(t) != before {
		t.Fatal("absence observation issued an embedding request")
	}
}

func nativeEmbeddingCount(t *testing.T) int {
	t.Helper()
	u, e := url.Parse(os.Getenv("CAREER_OPENVIKING_TEST_COUNTERS_URL"))
	if e != nil || u.User != nil || u.Scheme != "http" || u.Path != "/counts" || u.RawQuery != "" || u.Fragment != "" || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() {
		t.Fatal("explicit localhost synthetic model counter URL required")
	}
	transport := &http.Transport{Proxy: nil}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, e := client.Get(u.String())
	if e != nil {
		t.Fatal("synthetic model counter unavailable")
	}
	defer response.Body.Close()
	var count struct {
		EmbeddingRequests *int `json:"embedding_requests"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&count) != nil || count.EmbeddingRequests == nil || *count.EmbeddingRequests < 0 {
		t.Fatal("synthetic model counter invalid")
	}
	return *count.EmbeddingRequests
}

type nativeWriteProxy struct {
	server  *httptest.Server
	writes  atomic.Int64
	dropped atomic.Bool
}

func nativeWriteForwarder(t *testing.T, address string, before func(context.Context) bool, loseAcknowledgement bool) *nativeWriteProxy {
	t.Helper()
	target, _ := url.Parse(address)
	proxy := &nativeWriteProxy{}
	transport := &http.Transport{Proxy: nil}
	t.Cleanup(transport.CloseIdleConnections)
	forward := &http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	proxy.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstream := r.Clone(r.Context())
		upstream.RequestURI = ""
		upstream.URL.Scheme, upstream.URL.Host, upstream.Host = target.Scheme, target.Host, target.Host
		isWrite := r.Method == http.MethodPost && r.URL.Path == "/api/v1/content/write"
		if isWrite {
			if before != nil && !before(r.Context()) {
				w.WriteHeader(http.StatusRequestTimeout)
				return
			}
			proxy.writes.Add(1)
		}
		response, e := forward.Do(upstream)
		if e != nil {
			t.Error("controlled forwarding failed")
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer response.Body.Close()
		if isWrite && loseAcknowledgement && response.StatusCode == http.StatusOK {
			var result struct {
				ContentUpdated bool   `json:"content_updated"`
				VectorStatus   string `json:"vector_status"`
			}
			if decodeResponse(response, &result) != nil || !result.ContentUpdated || result.VectorStatus != "complete" {
				t.Error("official service did not acknowledge a completed write")
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			proxy.dropped.Store(true)
			connection, _, e := w.(http.Hijacker).Hijack()
			if e != nil {
				t.Error("controlled reply loss unavailable")
				return
			}
			_ = connection.Close()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(response.StatusCode)
		if _, e := io.Copy(w, io.LimitReader(response.Body, maxResponseBytes+1)); e != nil {
			t.Error("controlled forwarding response failed")
		}
	}))
	t.Cleanup(proxy.server.Close)
	return proxy
}

// Characterize the remote service's actual limit: separate generation paths
// protect the new file, but a retired write can recreate its old file after an
// earlier delete. A durable lifecycle fence must filter and clean that old ref.
func TestOpenVikingNativeLateWriteNeedsLifecycleFence(t *testing.T) {
	address, key := os.Getenv("CAREER_OPENVIKING_TEST_URL"), os.Getenv("CAREER_OPENVIKING_TEST_KEY")
	direct, e := New(address, key, 30*time.Second)
	if e != nil {
		t.Fatal("explicit isolated OpenViking configuration required")
	}
	defer direct.Close()
	arrived, release := make(chan struct{}, 1), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	proxy := nativeWriteForwarder(t, address, func(ctx context.Context) bool {
		select {
		case arrived <- struct{}{}:
		default:
		}
		select {
		case <-release:
			return true
		case <-ctx.Done():
			return false
		}
	}, false)
	delayed, e := New(proxy.server.URL, key, 30*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer delayed.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	scope := types.CareerScope{TenantID: uint64(time.Now().UnixMicro()), SubjectID: "web_user:synthetic-late-" + uuid.NewString()}
	oldRef := Ref{MemoryID: uuid.NewString(), Revision: 2, Generation: uuid.NewString()}
	newRef := Ref{MemoryID: oldRef.MemoryID, Revision: 3, Generation: uuid.NewString()}
	oldMemory := confirmedMemory()
	oldMemory.ID = oldRef.MemoryID
	oldMemory.Content = "QAOV-old-" + uuid.NewString()
	newMemory := *oldMemory
	newMemory.Content = "QAOV-new-" + uuid.NewString()
	newMemory.Revision = 3
	newMemory.ConfirmedRevision = &newRef.Revision
	for _, ref := range []Ref{oldRef, newRef} {
		t.Cleanup(func() {
			cleanup, done := context.WithTimeout(context.Background(), 30*time.Second)
			defer done()
			if e := direct.Delete(cleanup, scope, ref); e != nil && !errors.Is(e, ErrNotFound) {
				t.Errorf("late-write canary cleanup incomplete: %v", e)
			}
		})
	}
	finished := make(chan error, 1)
	go func() { finished <- delayed.Write(ctx, scope, oldRef, oldMemory) }()
	select {
	case <-arrived:
	case <-ctx.Done():
		t.Fatal("controlled old write did not arrive")
	}
	if e = direct.Delete(ctx, scope, oldRef); e != nil && !errors.Is(e, ErrNotFound) {
		t.Fatal(e)
	}
	if e = direct.Write(ctx, scope, newRef, &newMemory); e != nil {
		t.Fatal(e)
	}
	unblock()
	select {
	case e = <-finished:
		if e != nil {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal("controlled old write did not settle")
	}
	oldState, e := direct.Observe(ctx, scope, oldRef, digest(oldMemory.Content))
	if e != nil || oldState.ContentState != "matching" || oldState.MetadataState != "present" || oldState.RetrievalState != "visible" {
		t.Fatalf("late-write characterization failed: %+v %v", oldState, e)
	}
	newState, e := direct.Observe(ctx, scope, newRef, digest(newMemory.Content))
	if e != nil || newState.ContentState != "matching" || newState.MetadataState != "present" || newState.RetrievalState != "visible" {
		t.Fatalf("old write overwrote new generation: %+v %v", newState, e)
	}
	if e = direct.Delete(ctx, scope, oldRef); e != nil {
		t.Fatal(e)
	}
	oldState, e = direct.Observe(ctx, scope, oldRef, digest(oldMemory.Content))
	if e != nil || oldState.ContentState != "absent" || oldState.MetadataState != "absent" || oldState.RetrievalState != "absent" {
		t.Fatalf("settled old-write cleanup failed: %+v %v", oldState, e)
	}
	newState, e = direct.Observe(ctx, scope, newRef, digest(newMemory.Content))
	if e != nil || newState.ContentState != "matching" {
		t.Fatalf("old-generation cleanup removed current content: %v", e)
	}
	t.Log("new generation preserved; old generation required cleanup after its delayed write settled")
}

// The operator stops and restarts the actual isolated service between phases;
// a new client alone would not demonstrate storage surviving a process restart.
func TestOpenVikingNativeRestartRetention(t *testing.T) {
	phase, statePath := os.Getenv("CAREER_OPENVIKING_TEST_RESTART_PHASE"), os.Getenv("CAREER_OPENVIKING_TEST_RESTART_STATE")
	if (phase != "write" && phase != "verify") || statePath == "" {
		t.Fatal("explicit restart phase and private state path required")
	}
	c, e := New(os.Getenv("CAREER_OPENVIKING_TEST_URL"), os.Getenv("CAREER_OPENVIKING_TEST_KEY"), 30*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var state struct {
		Scope         types.CareerScope
		Live, Deleted Ref
		Memory        types.CareerMemorySnapshot
	}
	if phase == "write" {
		state.Scope = types.CareerScope{TenantID: uint64(time.Now().UnixMicro()), SubjectID: "web_user:synthetic-restart-" + uuid.NewString()}
		state.Live = Ref{MemoryID: uuid.NewString(), Revision: 2, Generation: uuid.NewString()}
		state.Deleted = Ref{MemoryID: uuid.NewString(), Revision: 2, Generation: uuid.NewString()}
		state.Memory = *confirmedMemory()
		state.Memory.ID = state.Live.MemoryID
		state.Memory.Content = "QAOV-" + uuid.NewString() + " 合成重启持久化验收。😀é"
		data, e := json.Marshal(state)
		if e != nil || os.WriteFile(statePath, data, 0600) != nil {
			t.Fatal("private restart state could not be saved")
		}
		if e = c.Write(ctx, state.Scope, state.Live, &state.Memory); e != nil {
			t.Fatal(e)
		}
		deleted := state.Memory
		deleted.ID = state.Deleted.MemoryID
		deleted.Content = "QAOV-deleted-" + uuid.NewString()
		if e = c.Write(ctx, state.Scope, state.Deleted, &deleted); e != nil {
			t.Fatal(e)
		}
		if e = c.Delete(ctx, state.Scope, state.Deleted); e != nil {
			t.Fatal(e)
		}
		t.Log("synthetic canary persisted; real service restart required before verify phase")
		return
	}
	data, e := os.ReadFile(statePath)
	if e != nil || json.Unmarshal(data, &state) != nil {
		t.Fatal("private restart state unavailable")
	}
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 30*time.Second)
		defer done()
		if e := c.Delete(cleanup, state.Scope, state.Live); e != nil && !errors.Is(e, ErrNotFound) {
			t.Errorf("restart canary cleanup incomplete: %v", e)
		}
	})
	content, e := c.Read(ctx, state.Scope, state.Live)
	if e != nil || content != state.Memory.Content {
		t.Fatalf("live original did not survive restart: %v", e)
	}
	hits, e := c.Find(ctx, state.Scope, state.Memory.Content, 5)
	if e != nil || len(hits) != 1 || hits[0].Ref != state.Live {
		t.Fatalf("persisted vector search count=%d err=%v", len(hits), e)
	}
	if _, e = c.Read(ctx, state.Scope, state.Deleted); !errors.Is(e, ErrNotFound) {
		t.Fatalf("deleted original revived: %v", e)
	}
	if e = c.Stat(ctx, state.Scope, state.Deleted); !errors.Is(e, ErrNotFound) {
		t.Fatalf("deleted metadata revived: %v", e)
	}
	for _, hit := range hits {
		if hit.Ref == state.Deleted {
			t.Fatal("deleted vector revived")
		}
	}
}
