package careeragentmodel

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeragent"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

type Error string

func (e Error) Error() string { return string(e) }

const (
	Unavailable     Error = "model_unavailable"
	Forbidden       Error = "model_transmission_not_authorized"
	InvalidInput    Error = "invalid_research_input"
	InvalidOutput   Error = "invalid_model_output"
	Timeout         Error = "model_timeout"
	Canceled        Error = "model_canceled"
	ProviderFailure Error = "model_failed"
)

type Config struct {
	Enabled         bool
	AllowedModelIDs []string
	Timeout         time.Duration
}

// Binding is server-issued persistent execution data, never an HTTP consent DTO.
// A repository must atomically consume exactly one send and budget before use.
type Binding = types.CareerAgentBinding
type ContinueSend func(context.Context, Binding) error
type Permit struct {
	prepared *careeragent.Prepared
	scope    types.CareerScope
	modelID  string
	binding  Binding
	fence    ContinueSend
	used     *atomic.Bool
	valid    bool
}

func (Permit) String() string   { return "private research permit [redacted]" }
func (Permit) GoString() string { return "private research permit [redacted]" }
func hashValid(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && strings.ToLower(s) == s
}
func idValid(s string) bool {
	id, e := uuid.Parse(s)
	return e == nil && id != uuid.Nil && id.String() == s
}
func validScope(s types.CareerScope) bool {
	kind, id, ok := strings.Cut(s.SubjectID, ":")
	p := types.Principal{Type: kind, ID: id}
	return s.TenantID != 0 && ok && kind == types.PrincipalWebUser && p.Valid() && p.StorageID() == s.SubjectID
}

// TrustedPermit must be called AFTER durable source/member/credential/consent/
// budget admission. It is deliberately inert without the live durable fence.
func TrustedPermit(scope types.CareerScope, modelID string, p *careeragent.Prepared, b Binding, fence ContinueSend) Permit {
	if !validScope(scope) || modelID == "" || fence == nil || !idValid(b.SessionID) || b.SessionRevision < 1 || b.Step < 1 || b.Step > careeragent.MaxSteps || !idValid(b.IntentID) || !idValid(b.RunID) || !idValid(b.LeaseToken) || !hashValid(b.ModelDigest) || !time.Now().Before(b.DeadlineAt) {
		return Permit{}
	}
	d, e := BuildDisclosure(p)
	if e != nil || p.ModelInput().Step != b.Step || d.PayloadDigest != b.PayloadDigest || d.EvidenceDigest != b.EvidenceDigest || d.ProtocolDigest != b.ProtocolDigest {
		return Permit{}
	}
	return Permit{prepared: p, scope: scope, modelID: modelID, binding: b, fence: fence, used: &atomic.Bool{}, valid: true}
}

type Result struct{ raw []byte }

func (Result) String() string               { return "private research action result [redacted]" }
func (Result) GoString() string             { return "private research action result [redacted]" }
func (Result) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }
func (r *Result) CopyRawOutput() []byte {
	if r == nil {
		return nil
	}
	return append([]byte(nil), r.raw...)
}

type Generator struct {
	models  interfaces.ModelService
	enabled bool
	allowed map[string]bool
	timeout time.Duration
	factory func(*careermodelsnapshot.Snapshot, types.CareerScope, string) (chat.Chat, error)
}

func New(models interfaces.ModelService, c Config) *Generator {
	limit := c.Timeout
	if limit <= 0 || limit > 30*time.Second {
		limit = 30 * time.Second
	}
	g := &Generator{models: models, enabled: c.Enabled, timeout: limit, allowed: map[string]bool{}, factory: func(s *careermodelsnapshot.Snapshot, scope types.CareerScope, id string) (chat.Chat, error) {
		return s.NewChat(scope, id)
	}}
	for _, id := range c.AllowedModelIDs {
		if id != "" {
			g.allowed[id] = true
		}
	}
	return g
}
func safeError(ctx context.Context, fallback Error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return Timeout
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return Canceled
	}
	return fallback
}
func (g *Generator) frozen(ctx context.Context, scope types.CareerScope, id, expected string) (*careermodelsnapshot.Snapshot, error) {
	m, e := g.models.GetModelByID(ctx, id)
	if e != nil || m == nil {
		return nil, safeError(ctx, Unavailable)
	}
	s, e := careermodelsnapshot.Freeze(m)
	if e != nil || !s.ValidFor(scope, id) {
		return nil, Unavailable
	}
	d, e := s.Digest()
	if e != nil || d != expected {
		return nil, Unavailable
	}
	if _, e = s.Disclosure(scope, id); e != nil {
		return nil, Unavailable
	}
	return s, nil
}

// Select is a no-send recipient preview. Its fingerprint includes the personal
// credential binding when the injected private model service supplies one.
func Select(ctx context.Context, models interfaces.ModelService, c Config, id string) (*careermodelsnapshot.Disclosure, error) {
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, Forbidden
	}
	allowed := false
	for _, candidate := range c.AllowedModelIDs {
		if candidate == id && id != "" {
			allowed = true
		}
	}
	if !c.Enabled || !allowed || models == nil {
		return nil, Unavailable
	}
	m, e := models.GetModelByID(api.WithPrivateModelCall(ctx), id)
	if e != nil || m == nil {
		return nil, Unavailable
	}
	s, e := careermodelsnapshot.Freeze(m)
	if e != nil {
		return nil, Unavailable
	}
	d, e := s.Disclosure(scope, id)
	if e != nil {
		return nil, Unavailable
	}
	return d, nil
}

// Generate makes one native nonstream request. Mandatory durable checks bracket
// it; the caller must also cancel ctx on in-flight revocation and recheck again
// at persistence/read. A local cancellation cannot recall already sent bytes.
func (g *Generator) Generate(ctx context.Context, id string, p *careeragent.Prepared, permit Permit) (*Result, error) {
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, Forbidden
	}
	if g == nil || !g.enabled || g.models == nil || !g.allowed[id] {
		return nil, Unavailable
	}
	d, e := authorizedDisclosure(p, scope, id, permit)
	if e != nil {
		return nil, e
	}
	b := permit.binding
	ctx, cancel := context.WithDeadline(api.WithPrivateModelCall(ctx), b.DeadlineAt)
	defer cancel()
	ctx, limit := context.WithTimeout(ctx, g.timeout)
	defer limit()
	if ctx.Err() != nil {
		return nil, safeError(ctx, ProviderFailure)
	}
	client, e := g.admit(ctx, scope, id, permit)
	if e != nil {
		return nil, e
	}
	response, e := client.Chat(ctx, d.Messages, &chat.ChatOptions{Temperature: 0, MaxTokens: 8192, CacheRetention: api.CacheRetentionNone})
	if e != nil {
		return nil, safeError(ctx, ProviderFailure)
	}
	return g.complete(ctx, scope, id, p, permit, response)
}

func authorizedDisclosure(p *careeragent.Prepared, scope types.CareerScope, id string, permit Permit) (*Disclosure, error) {
	d, e := BuildDisclosure(p)
	if e != nil {
		return nil, InvalidInput
	}
	b := permit.binding
	if !permit.valid || permit.used == nil || permit.fence == nil || permit.prepared != p || permit.scope != scope || permit.modelID != id || !time.Now().Before(b.DeadlineAt) || d.PayloadDigest != b.PayloadDigest || d.EvidenceDigest != b.EvidenceDigest || d.ProtocolDigest != b.ProtocolDigest || p.ModelInput().Step != b.Step {
		return nil, Forbidden
	}
	return d, nil
}
func (g *Generator) admit(ctx context.Context, scope types.CareerScope, id string, permit Permit) (chat.Chat, error) {
	s, e := g.frozen(ctx, scope, id, permit.binding.ModelDigest)
	if e != nil {
		return nil, e
	}
	client, e := g.factory(s, scope, id)
	if e != nil || client == nil {
		return nil, safeError(ctx, Unavailable)
	}
	// Copies share this atom. Consume before fence errors so an ambiguous check
	// cannot be retried with the same internal execution permit.
	if !permit.used.CompareAndSwap(false, true) {
		return nil, Forbidden
	}
	if e = permit.fence(ctx, permit.binding); e != nil {
		return nil, safeError(ctx, Forbidden)
	}
	if ctx.Err() != nil {
		return nil, safeError(ctx, ProviderFailure)
	}
	return client, nil
}
func (g *Generator) complete(ctx context.Context, scope types.CareerScope, id string, p *careeragent.Prepared, permit Permit, response *types.ChatResponse) (*Result, error) {
	if ctx.Err() != nil {
		return nil, safeError(ctx, ProviderFailure)
	}
	if response == nil || response.FinishReason != "stop" && response.FinishReason != "end_turn" || len(response.ToolCalls) != 0 {
		return nil, InvalidOutput
	}
	raw := []byte(response.Content)
	if _, e := p.Parse(raw); e != nil {
		return nil, InvalidOutput
	}
	if _, e := g.frozen(ctx, scope, id, permit.binding.ModelDigest); e != nil {
		return nil, e
	}
	if e := permit.fence(ctx, permit.binding); e != nil {
		return nil, safeError(ctx, Forbidden)
	}
	if ctx.Err() != nil {
		return nil, safeError(ctx, ProviderFailure)
	}
	return &Result{raw: append([]byte(nil), raw...)}, nil
}
