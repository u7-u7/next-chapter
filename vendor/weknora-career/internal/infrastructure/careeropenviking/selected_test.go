package careeropenviking

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestFindSelectedRestrictsOneRequestToExactImmutableRefs(t *testing.T) {
	second := Ref{MemoryID: "b35553c7-5262-45dd-8bcb-ac49a9d536e2", Revision: 4, Generation: "ee9ab9b3-4d49-4c09-89b5-9e12e7837dd4"}
	who, firstURI, _ := bound(testScope, testRef)
	secondURI, _ := second.uri(who)
	calls := 0
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var input struct {
			Query       string   `json:"query"`
			Targets     []string `json:"target_uri"`
			ContextType string   `json:"context_type"`
			Level       int      `json:"level"`
			Limit       int      `json:"limit"`
			Tags        []string `json:"tags"`
			ReadContent bool     `json:"read_content"`
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/search/find" || json.NewDecoder(r.Body).Decode(&input) != nil {
			t.Error("unexpected selected search protocol")
		}
		if len(input.Targets) != 2 || input.Targets[0] != firstURI || input.Targets[1] != secondURI || input.Query != "SYNTHETIC selected query" || input.ContextType != "memory" || input.Level != 2 || input.Limit != 2 || input.ReadContent || len(input.Tags) != 1 || input.Tags[0] != "app=weknora-career" {
			t.Error("selected targets or bounded fields changed")
		}
		if r.Header.Get("X-OpenViking-Account") != who.account || r.Header.Get("X-OpenViking-User") != who.user || r.Header.Get("X-OpenViking-Role") != "user" || strings.Contains(strings.Join(input.Targets, " "), "synthetic-owner") {
			t.Error("plain owner or wrong trusted identity")
		}
		reply(w, map[string]interface{}{"memories": []interface{}{map[string]interface{}{"uri": secondURI, "context_type": "memory", "level": 2, "score": 2.4, "abstract": "untrusted remote text"}}})
	})
	out, e := c.FindSelected(context.Background(), testScope, []Ref{testRef, second}, "SYNTHETIC selected query", 2)
	if e != nil || len(out) != 1 || out[0].Ref != second || out[0].Score != 2.4 || calls != 1 {
		t.Fatalf("selected query failed: hits=%d calls=%d error=%v", len(out), calls, e)
	}
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), "untrusted remote text") {
		t.Fatal("remote body escaped opaque candidates")
	}
}

func TestFindSelectedRejectsUnselectedSameOwnerAndDuplicateHits(t *testing.T) {
	who, uri, _ := bound(testScope, testRef)
	outsider := testRef
	outsider.Generation = "ab4692a6-ff38-49cc-b03e-fe5dfb773493"
	outsideURI, _ := outsider.uri(who)
	for _, scenario := range []string{"unselected", "duplicate", "wrong_type", "over_limit", "error"} {
		t.Run(scenario, func(t *testing.T) {
			calls := 0
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if scenario == "error" {
					w.WriteHeader(503)
					_, _ = w.Write([]byte(`{"status":"error","error":{"code":"FAILED","message":"private provider body"}}`))
					return
				}
				target, kind := uri, "memory"
				if scenario == "unselected" {
					target = outsideURI
				}
				if scenario == "wrong_type" {
					kind = "resource"
				}
				hit := map[string]interface{}{"uri": target, "context_type": kind, "level": 2, "score": 1.2}
				hits := []interface{}{hit}
				if scenario == "duplicate" || scenario == "over_limit" {
					hits = append(hits, hit)
				}
				reply(w, map[string]interface{}{"memories": hits})
			})
			limit := 2
			if scenario == "over_limit" {
				limit = 1
			}
			hits, e := c.FindSelected(context.Background(), testScope, []Ref{testRef}, "SYNTHETIC query", limit)
			want := ErrProtocol
			if scenario == "error" {
				want = ErrUnavailable
			}
			if !errors.Is(e, want) || hits != nil || calls != 1 || strings.Contains(e.Error(), "private provider body") {
				t.Fatalf("candidate boundary error=%v calls=%d", e, calls)
			}
		})
	}
}

func TestFindSelectedInvalidSelectionNeverReachesProvider(t *testing.T) {
	calls := 0
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		reply(w, map[string]interface{}{"memories": []interface{}{}})
	})
	invalid := testRef
	invalid.Generation = "invalid"
	for _, refs := range [][]Ref{nil, {}, {testRef, testRef}, {invalid}, {testRef, testRef, testRef, testRef, testRef, testRef}} {
		if out, e := c.FindSelected(context.Background(), testScope, refs, "query", 1); !errors.Is(e, ErrInvalid) || out != nil {
			t.Fatal("invalid selection admitted")
		}
	}
	for _, limit := range []int{0, 6} {
		if _, e := c.FindSelected(context.Background(), testScope, []Ref{testRef}, "query", limit); !errors.Is(e, ErrInvalid) {
			t.Fatal("invalid limit admitted")
		}
	}
	for _, query := range []string{"", " ", strings.Repeat("a", 1001), "invalid\x00query"} {
		if _, e := c.FindSelected(context.Background(), testScope, []Ref{testRef}, query, 1); !errors.Is(e, ErrInvalid) {
			t.Fatal("invalid query admitted")
		}
	}
	if _, e := c.FindSelected(context.Background(), types.CareerScope{TenantID: 1, SubjectID: "api_key:machine"}, []Ref{testRef}, "query", 1); !errors.Is(e, ErrInvalid) {
		t.Fatal("machine scope admitted")
	}
	if calls != 0 {
		t.Fatal("invalid selection reached provider")
	}
}
