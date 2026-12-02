package careeropenviking

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

const testKey = "synthetic-root-key-0000000000000000000000"

var testScope = types.CareerScope{TenantID: 17, SubjectID: "web_user:synthetic-owner"}
var testRef = Ref{MemoryID: "533b027a-66e9-48d3-a764-60bc49b64631", Revision: 2, Generation: "ce04496d-dd4a-4958-a7fd-316a13871c2a"}

func confirmedMemory() *types.CareerMemorySnapshot {
	revision := int64(2)
	return &types.CareerMemorySnapshot{ID: testRef.MemoryID, Revision: revision, CareerMemoryContent: types.CareerMemoryContent{Kind: types.MemoryKindTask, Content: "合成任务经验：先说明边界，再核对运行结果。😀é"}, Status: types.CareerMemoryConfirmed, Origin: types.CareerMemoryOrigin, SourceRefs: []types.CareerMemorySourceRef{}, ConfirmedRevision: &revision, CreatedAt: time.Date(2026, 11, 5, 1, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 11, 5, 1, 1, 0, 0, time.UTC)}
}

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, e := New(server.URL, testKey, time.Second)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(client.Close)
	return client
}

func reply(w http.ResponseWriter, value interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "ok", "result": value})
}

func TestProjectionUsesOpaqueScopeAndExactConfirmedBody(t *testing.T) {
	memory := confirmedMemory()
	who, uri, _ := bound(testScope, testRef)
	calls := 0
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-API-Key") != testKey || r.Header.Get("X-OpenViking-Account") != who.account || r.Header.Get("X-OpenViking-User") != who.user || r.Header.Get("X-OpenViking-Role") != "user" || strings.Contains(uri, "synthetic-owner") {
			t.Error("wrong trusted identity boundary")
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/content/read" {
			if r.URL.Query().Get("uri") != uri || r.URL.Query().Has("raw") {
				t.Error("unbounded read")
			}
			reply(w, memory.Content)
			return
		}
		var body map[string]interface{}
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/content/write" || json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("wrong write protocol")
		}
		if body["uri"] != uri || body["content"] != memory.Content || body["mode"] != "replace" || body["wait"] != true || len(body) != 6 {
			t.Error("unexpected projection payload")
		}
		reply(w, map[string]interface{}{"uri": uri, "content_updated": true, "vector_status": "complete"})
	})
	if e := c.Write(context.Background(), testScope, testRef, memory); e != nil {
		t.Fatal(e)
	}
	if calls != 2 {
		t.Fatalf("write/read-back calls=%d", calls)
	}
	memory.Status = types.CareerMemoryPending
	memory.ConfirmedRevision = nil
	if e := c.Write(context.Background(), testScope, testRef, memory); !errors.Is(e, ErrInvalid) || calls != 2 {
		t.Fatal("pending memory reached provider")
	}
	other, _ := scopeIdentity(types.CareerScope{TenantID: 18, SubjectID: testScope.SubjectID})
	peer, _ := scopeIdentity(types.CareerScope{TenantID: 17, SubjectID: "web_user:second-owner"})
	if other.account == who.account || peer.user == who.user {
		t.Fatal("scope collision")
	}
}

func TestWriteReconciliationDoesNotPretendMaintenanceOrReadbackSucceeded(t *testing.T) {
	_, uri, _ := bound(testScope, testRef)
	for _, status := range []string{"queued", "skipped", "deferred", "complete"} {
		t.Run(status, func(t *testing.T) {
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					reply(w, "different remote bytes")
					return
				}
				reply(w, map[string]interface{}{"uri": uri, "content_updated": true, "vector_status": status})
			})
			want := ErrMaintenance
			if status == "complete" {
				want = ErrProtocol
			}
			if e := c.Write(context.Background(), testScope, testRef, confirmedMemory()); !errors.Is(e, want) {
				t.Fatalf("got %v want %v", e, want)
			}
		})
	}
}

func TestFindConstrainedAndUntrustedCandidateRejected(t *testing.T) {
	who, uri, _ := bound(testScope, testRef)
	for _, candidate := range []string{uri, "viking://resources/shared.md", uri + "#chunk_0001", strings.Replace(uri, "/2-", "/02-", 1)} {
		t.Run(candidate, func(t *testing.T) {
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]interface{}
				if json.NewDecoder(r.Body).Decode(&body) != nil {
					t.Error("invalid input")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if body["target_uri"] != root(who) || body["level"] != float64(2) || body["context_type"] != "memory" || body["read_content"] != false {
					t.Error("unscoped search")
				}
				reply(w, map[string]interface{}{"memories": []interface{}{map[string]interface{}{"uri": candidate, "level": 2, "context_type": "memory", "score": 2.7, "abstract": "remote private text must not be forwarded"}}})
			})
			out, e := c.Find(context.Background(), testScope, "合成查询", 2)
			if candidate != uri {
				if !errors.Is(e, ErrProtocol) || out != nil {
					t.Fatal("unsafe candidate accepted")
				}
				return
			}
			if e != nil || len(out) != 1 || out[0].Ref != testRef || out[0].Score != 2.7 {
				t.Fatalf("valid candidate lost: %v %v", out, e)
			}
		})
	}
}

func TestFailuresAreBoundedAndNeverRetriedOrEchoed(t *testing.T) {
	for _, status := range []int{302, 401, 403, 404, 429, 500, 200} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			calls := 0
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Location", "/unexpected-redirect")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"status":"error","error":{"code":"NOT_FOUND","message":"private body secret"}}`))
			})
			_, e := c.Read(context.Background(), testScope, testRef)
			if e == nil || strings.Contains(e.Error(), "private body") || calls != 1 {
				t.Fatalf("unbounded error %v calls=%d", e, calls)
			}
			if status == 404 && !errors.Is(e, ErrNotFound) {
				t.Fatal("explicit absence lost")
			}
			if (status == 401 || status == 403) && !errors.Is(e, ErrUnauthorized) {
				t.Fatal("auth failure mistaken for absence")
			}
		})
	}
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", maxResponseBytes+1)))
	})
	if _, e := c.Read(context.Background(), testScope, testRef); !errors.Is(e, ErrProtocol) {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := c.Read(ctx, testScope, testRef); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}

func TestRejectInvalidEndpointAndReference(t *testing.T) {
	for _, address := range []string{"http://example.com", "http://localhost", "https://u:p@example.com", "https://example.com/api", "https://example.com?q=private", "file:///tmp/ov"} {
		if _, e := New(address, testKey, time.Second); !errors.Is(e, ErrConfig) {
			t.Fatalf("accepted %s", address)
		}
	}
	for _, scope := range []types.CareerScope{{}, {TenantID: 1, SubjectID: "api_key:machine"}} {
		if _, e := scopeIdentity(scope); !errors.Is(e, ErrInvalid) {
			t.Fatal("non-web identity accepted")
		}
	}
	for _, ref := range []Ref{{MemoryID: "../private", Revision: 2, Generation: testRef.Generation}, {MemoryID: testRef.MemoryID, Revision: 2}, {MemoryID: testRef.MemoryID, Revision: 0, Generation: testRef.Generation}} {
		if _, _, e := bound(testScope, ref); !errors.Is(e, ErrInvalid) {
			t.Fatal("invalid ref accepted")
		}
	}
}

func TestObserveReconcilesStatesWithoutAnotherContentSend(t *testing.T) {
	_, uri, _ := bound(testScope, testRef)
	for _, state := range []string{"matching", "different", "absent", "unauthorized", "index_unavailable", "wrong_ref"} {
		t.Run(state, func(t *testing.T) {
			calls := 0
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				switch r.URL.Path {
				case "/api/v1/content/read":
					if state == "absent" {
						w.WriteHeader(http.StatusNotFound)
						_, _ = w.Write([]byte(`{"status":"error","error":{"code":"NOT_FOUND"}}`))
						return
					}
					content := "exact memory"
					if state == "different" {
						content = "other remote bytes"
					}
					reply(w, content)
				case "/api/v1/fs/stat":
					if state == "unauthorized" {
						w.WriteHeader(http.StatusForbidden)
						return
					}
					if state == "absent" {
						w.WriteHeader(http.StatusNotFound)
						_, _ = w.Write([]byte(`{"status":"error","error":{"code":"NOT_FOUND"}}`))
						return
					}
					reply(w, map[string]interface{}{"uri": uri})
				case "/api/v1/search/find":
					if state == "index_unavailable" {
						w.WriteHeader(http.StatusServiceUnavailable)
						_, _ = w.Write([]byte(`{"status":"error","error":{"code":"UNAVAILABLE"}}`))
						return
					}
					var body map[string]interface{}
					if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil || body["query"] != "" || body["target_uri"] != uri || body["read_content"] != false {
						t.Error("observation sent a query or wrong target")
					}
					hits := []interface{}{}
					if state != "absent" {
						hitURI := uri
						if state == "wrong_ref" {
							other := testRef
							other.Revision++
							who, _ := scopeIdentity(testScope)
							hitURI, _ = other.uri(who)
						}
						hits = append(hits, map[string]interface{}{"uri": hitURI, "level": 2, "context_type": "memory", "score": 0})
					}
					reply(w, map[string]interface{}{"memories": hits})
				default:
					t.Error("unexpected mutation during observation")
					w.WriteHeader(http.StatusBadRequest)
				}
			})
			out, e := c.Observe(context.Background(), testScope, testRef, digest("exact memory"))
			if state == "unauthorized" {
				if !errors.Is(e, ErrUnauthorized) || out.ContentState != "matching" || out.MetadataState != "unknown" || out.RetrievalState != "unknown" || calls != 2 {
					t.Fatalf("auth failure became absence: %+v %v calls=%d", out, e, calls)
				}
				return
			}
			if state == "index_unavailable" {
				if !errors.Is(e, ErrUnavailable) || out.ContentState != "matching" || out.MetadataState != "present" || out.RetrievalState != "unknown" || calls != 3 {
					t.Fatalf("retrieval failure became absence: %+v %v calls=%d", out, e, calls)
				}
				return
			}
			if state == "wrong_ref" {
				if !errors.Is(e, ErrProtocol) || out.ContentState != "matching" || out.MetadataState != "present" || out.RetrievalState != "unknown" {
					t.Fatalf("other revision certified this ref: %+v %v", out, e)
				}
				return
			}
			if e != nil || out.ContentState != state || calls != 3 {
				t.Fatalf("observation %+v error=%v calls=%d", out, e, calls)
			}
			if state == "absent" && (out.MetadataState != "absent" || out.RetrievalState != "absent") {
				t.Fatal("incomplete absence states")
			}
			if state != "absent" && (out.MetadataState != "present" || out.RetrievalState != "visible") {
				t.Fatal("lost present states")
			}
			if _, e = c.Observe(context.Background(), testScope, testRef, "invalid"); !errors.Is(e, ErrInvalid) || calls != 3 {
				t.Fatal("invalid hash reached provider")
			}
		})
	}
}
