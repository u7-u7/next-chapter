package careeropenviking

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/careermemory"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// Ref is an immutable outbox identity, not an authorization. A fresh generation
// has a separate remote file so a late old write cannot overwrite a newer one.
type Ref struct {
	MemoryID   string
	Revision   int64
	Generation string
}

func validID(s string) bool {
	u, e := uuid.Parse(s)
	return e == nil && u != uuid.Nil && u.String() == s
}

func scopeIdentity(scope types.CareerScope) (identity, error) {
	prefix := types.PrincipalWebUser + ":"
	if scope.TenantID == 0 || !strings.HasPrefix(scope.SubjectID, prefix) || len(scope.SubjectID) <= len(prefix) || len(scope.SubjectID) > 512 {
		return identity{}, ErrInvalid
	}
	return identity{account: "career-" + digest("tenant:"+strconv.FormatUint(scope.TenantID, 10)), user: "career-" + digest(scope.SubjectID)}, nil
}

func root(who identity) string { return "viking://user/" + who.user + "/memories/weknora-career" }

func (ref Ref) uri(who identity) (string, error) {
	if !validID(ref.MemoryID) || !validID(ref.Generation) || ref.Revision < 1 || ref.Revision > types.CareerMemoryMaxRevisions {
		return "", ErrInvalid
	}
	return fmt.Sprintf("%s/%s/%d-%s.md", root(who), ref.MemoryID, ref.Revision, ref.Generation), nil
}

func bound(scope types.CareerScope, ref Ref) (identity, string, error) {
	who, e := scopeIdentity(scope)
	if e != nil {
		return who, "", e
	}
	uri, e := ref.uri(who)
	return who, uri, e
}

// Write sends only the confirmed memory body, never its linked source originals.
// The caller must already hold valid separate projection consent for these exact
// bytes, recipient and revision. HTTP failure may follow a committed file write:
// the durable worker must reconcile it rather than assume nothing was sent.
func (c *Client) Write(ctx context.Context, scope types.CareerScope, ref Ref, memory *types.CareerMemorySnapshot) error {
	who, uri, e := bound(scope, ref)
	if e != nil {
		return e
	}
	if careermemory.ValidateSnapshot(memory) != nil || memory.ID != ref.MemoryID || memory.Revision != ref.Revision || memory.Status != types.CareerMemoryConfirmed {
		return ErrInvalid
	}
	input := struct {
		URI     string   `json:"uri"`
		Content string   `json:"content"`
		Mode    string   `json:"mode"`
		TagMode string   `json:"tag_mode"`
		Wait    bool     `json:"wait"`
		Tags    []string `json:"tags"`
	}{URI: uri, Content: memory.Content, Mode: "replace", TagMode: "replace", Wait: true, Tags: []string{"app=weknora-career"}}
	var result struct {
		URI            string `json:"uri"`
		ContentUpdated bool   `json:"content_updated"`
		VectorStatus   string `json:"vector_status"`
	}
	if e = c.call(ctx, who, http.MethodPost, "/api/v1/content/write", nil, input, &result); e != nil {
		return e
	}
	if result.URI != uri || !result.ContentUpdated {
		return ErrProtocol
	}
	if result.VectorStatus != "complete" {
		return ErrMaintenance
	}
	actual, e := c.Read(ctx, scope, ref)
	if e != nil {
		return e
	}
	if actual != memory.Content {
		return ErrProtocol
	}
	return nil
}

func (c *Client) Read(ctx context.Context, scope types.CareerScope, ref Ref) (string, error) {
	who, uri, e := bound(scope, ref)
	if e != nil {
		return "", e
	}
	var content string
	e = c.call(ctx, who, http.MethodGet, "/api/v1/content/read", url.Values{"uri": {uri}}, nil, &content)
	return content, e
}

func (c *Client) Stat(ctx context.Context, scope types.CareerScope, ref Ref) error {
	who, uri, e := bound(scope, ref)
	if e != nil {
		return e
	}
	var result struct {
		URI string `json:"uri"`
	}
	if e = c.call(ctx, who, http.MethodGet, "/api/v1/fs/stat", url.Values{"uri": {uri}}, nil, &result); e != nil {
		return e
	}
	if result.URI != uri {
		return ErrProtocol
	}
	return nil
}

// Delete waits for remote maintenance, but its acknowledgement is not proof of
// complete deletion from parent summaries, caches, backups or late in-flight IO.
func (c *Client) Delete(ctx context.Context, scope types.CareerScope, ref Ref) error {
	who, uri, e := bound(scope, ref)
	if e != nil {
		return e
	}
	return c.call(ctx, who, http.MethodDelete, "/api/v1/fs", url.Values{"uri": {uri}, "recursive": {"false"}, "wait": {"true"}}, nil, nil)
}

type Candidate struct {
	Ref   Ref
	Score float64
}

func parseRef(who identity, uri string) (Ref, error) {
	prefix := root(who) + "/"
	if !strings.HasPrefix(uri, prefix) {
		return Ref{}, ErrProtocol
	}
	parts := strings.Split(strings.TrimPrefix(uri, prefix), "/")
	if len(parts) != 2 || !strings.HasSuffix(parts[1], ".md") {
		return Ref{}, ErrProtocol
	}
	revision, generation, ok := strings.Cut(strings.TrimSuffix(parts[1], ".md"), "-")
	n, e := strconv.ParseInt(revision, 10, 64)
	if !ok || e != nil || strconv.FormatInt(n, 10) != revision {
		return Ref{}, ErrProtocol
	}
	ref := Ref{parts[0], n, generation}
	canonical, e := ref.uri(who)
	if e != nil || canonical != uri {
		return Ref{}, ErrProtocol
	}
	return ref, nil
}

// Find returns opaque candidates only. Remote snippets are never usable memory:
// the repository must rehydrate and recheck consent, current version, sources,
// purpose, expiry and deletion generation before any candidate reaches a model.
func (c *Client) Find(ctx context.Context, scope types.CareerScope, query string, limit int) ([]Candidate, error) {
	who, e := scopeIdentity(scope)
	if e != nil || !types.InterviewTextValid(query, 1000, false) || limit < 1 || limit > 20 {
		return nil, ErrInvalid
	}
	return c.find(ctx, who, root(who), query, limit)
}

// FindSelected limits remote search to the exact immutable grants separately
// disclosed by the caller. A same-owner hit outside that selection is still a
// protocol failure: an opaque user subtree alone is not purpose authorization.
func (c *Client) FindSelected(ctx context.Context, scope types.CareerScope, refs []Ref, query string, limit int) ([]Candidate, error) {
	who, e := scopeIdentity(scope)
	if e != nil || !types.InterviewTextValid(query, 1000, false) || len(refs) < 1 || len(refs) > 5 || limit < 1 || limit > 5 {
		return nil, ErrInvalid
	}
	targets := make([]string, 0, len(refs))
	selected := make(map[Ref]bool, len(refs))
	for _, ref := range refs {
		uri, e := ref.uri(who)
		if e != nil || selected[ref] {
			return nil, ErrInvalid
		}
		selected[ref] = true
		targets = append(targets, uri)
	}
	out, e := c.find(ctx, who, targets, query, limit)
	if e != nil {
		return nil, e
	}
	for _, hit := range out {
		if !selected[hit.Ref] {
			return nil, ErrProtocol
		}
	}
	return out, nil
}

// Only callers that already constructed a canonical private target may use the
// query-less path; it inspects filtered records without another embedding call.
func (c *Client) find(ctx context.Context, who identity, target interface{}, query string, limit int) ([]Candidate, error) {
	input := map[string]interface{}{"query": query, "target_uri": target, "context_type": "memory", "level": 2, "limit": limit, "tags": []string{"app=weknora-career"}, "read_content": false}
	var result struct {
		Memories []struct {
			URI         string  `json:"uri"`
			ContextType string  `json:"context_type"`
			Level       int     `json:"level"`
			Score       float64 `json:"score"`
		} `json:"memories"`
	}
	if e := c.call(ctx, who, http.MethodPost, "/api/v1/search/find", nil, input, &result); e != nil {
		return nil, e
	}
	if result.Memories == nil || len(result.Memories) > limit {
		return nil, ErrProtocol
	}
	out := []Candidate{}
	seen := map[string]bool{}
	for _, hit := range result.Memories {
		ref, err := parseRef(who, hit.URI)
		if err != nil || hit.ContextType != "memory" || hit.Level != 2 || math.IsNaN(hit.Score) || math.IsInf(hit.Score, 0) || seen[hit.URI] {
			return nil, ErrProtocol
		}
		seen[hit.URI] = true
		out = append(out, Candidate{Ref: ref, Score: hit.Score})
	}
	return out, nil
}
