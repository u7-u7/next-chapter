package careeropenviking

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// DescribeSelected is the exact non-secret request used by FindSelected. It
// never fetches data, authorizes a source, or discloses the operator API key.
func DescribeSelected(scope types.CareerScope, refs []Ref, query string, limit int) (*types.CareerEvaluationOVRequest, error) {
	who, e := scopeIdentity(scope)
	if e != nil || len(refs) < 1 || len(refs) > 5 || limit < 1 || limit > len(refs) || len(query) > 4096 || !types.InterviewTextValid(query, 1000, false) {
		return nil, ErrInvalid
	}
	targets := make([]string, 0, len(refs))
	seen := map[Ref]bool{}
	for _, ref := range refs {
		uri, e := ref.uri(who)
		if e != nil || seen[ref] {
			return nil, ErrInvalid
		}
		seen[ref] = true
		targets = append(targets, uri)
	}
	return &types.CareerEvaluationOVRequest{Method: "POST", Path: "/api/v1/search/find", Account: who.account, User: who.user, Role: "user", Body: types.CareerEvaluationOVFindBody{ContextType: "memory", Level: 2, Limit: limit, Query: query, ReadContent: false, Tags: []string{"app=weknora-career"}, TargetURI: targets}}, nil
}
func SelectedRequestDigest(request types.CareerEvaluationOVRequest) string {
	raw, _ := json.Marshal(struct {
		Version string
		Request types.CareerEvaluationOVRequest
	}{"career-openviking-selected-find/v1", request})
	return digest(string(raw))
}

type SelectedFinder interface {
	FindSelected(context.Context, types.CareerScope, []Ref, string, int) ([]Candidate, error)
}
type SelectedBinding struct {
	RunID, CaseID, RecipientDigest, PayloadDigest, ProtocolVersion string
	DeadlineAt                                                     time.Time
}
type SelectedPermit struct {
	scope         types.CareerScope
	binding       SelectedBinding
	requestDigest string
	used          *atomic.Bool
	valid         bool
}

func (SelectedPermit) String() string               { return "private selected-search permit [redacted]" }
func (SelectedPermit) GoString() string             { return "private selected-search permit [redacted]" }
func (SelectedPermit) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }
func selectedDigestValid(value string) bool {
	b, e := hex.DecodeString(value)
	return e == nil && len(b) == 32 && hex.EncodeToString(b) == value
}

// This process-local fence supplements durable consumption; it cannot establish
// consent or prove the endpoint of an arbitrary injected SelectedFinder.
func TrustedSelectedPermit(scope types.CareerScope, request types.CareerEvaluationOVRequest, expected string, binding SelectedBinding, consumed bool) SelectedPermit {
	if !consumed || !validID(binding.RunID) || !validID(binding.CaseID) || !selectedDigestValid(binding.RecipientDigest) || !selectedDigestValid(binding.PayloadDigest) || binding.ProtocolVersion != types.CareerEvaluationRunProtocol || SelectedRequestDigest(request) != expected || !time.Now().Before(binding.DeadlineAt) {
		return SelectedPermit{}
	}
	if _, e := scopeIdentity(scope); e != nil {
		return SelectedPermit{}
	}
	return SelectedPermit{scope: scope, binding: binding, requestDigest: expected, used: &atomic.Bool{}, valid: true}
}
func SendSelected(ctx context.Context, remote SelectedFinder, scope types.CareerScope, refs []Ref, query string, k int, binding SelectedBinding, permit SelectedPermit) ([]Candidate, error) {
	request, e := DescribeSelected(scope, refs, query, k)
	if e != nil {
		return nil, e
	}
	if remote == nil || !permit.valid || permit.used == nil || permit.scope != scope || permit.binding != binding || SelectedRequestDigest(*request) != permit.requestDigest || !time.Now().Before(binding.DeadlineAt) || ctx.Err() != nil {
		return nil, ErrUnauthorized
	}
	if !permit.used.CompareAndSwap(false, true) {
		return nil, ErrUnauthorized
	}
	call, cancel := context.WithDeadline(ctx, binding.DeadlineAt)
	defer cancel()
	return remote.FindSelected(call, scope, refs, query, k)
}
