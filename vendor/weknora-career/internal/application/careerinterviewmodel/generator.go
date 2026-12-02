package careerinterviewmodel

import (
	"context"
	"encoding/hex"
	"errors"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerinterview"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"strings"
	"sync/atomic"
	"time"
)

// Binding is internal worker data, NOT a public DTO or proof of consent.
// IntentID is the server-issued random consent nonce; RunID and LeaseToken are
// independently server-issued. The repository must verify every field.
type Binding struct {
	IntentID, RunID, SessionID                 string
	SessionRevision                            int64
	ExpectedNextSequence                       int
	Operation                                  string
	PayloadDigest, ModelDigest, ProtocolDigest string
	LeaseToken                                 string
	DeadlineAt                                 time.Time
}

// ContinueSend must revalidate persisted consumed-send state and current lease,
// complete binding, session-global head/slot, live source pins and membership.
// It never consumes a second send or creates/retries a run. Errors fail closed.
type ContinueSend func(context.Context, Binding) error

type Permit struct {
	prepared *careerinterview.Prepared
	scope    types.CareerScope
	modelID  string
	binding  Binding
	fence    ContinueSend
	used     *atomic.Bool
	valid    bool
}

func (Permit) String() string   { return "private interview permit [redacted]" }
func (Permit) GoString() string { return "private interview permit [redacted]" }

func hashValid(s string) bool {
	if s == types.CareerMemoryContextErasedDigest {
		return false
	}
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && s == strings.ToLower(s)
}
func validScope(scope types.CareerScope) bool {
	kind, id, ok := strings.Cut(scope.SubjectID, ":")
	principal := types.Principal{Type: kind, ID: id}
	return scope.TenantID != 0 && ok && kind == types.PrincipalWebUser && principal.Valid() && principal.StorageID() == scope.SubjectID
}

func idValid(s string) bool {
	id, e := uuid.Parse(s)
	return e == nil && id != uuid.Nil && id.String() == s
}

// TrustedPermit is only for the trusted worker AFTER the persisted repository
// has claimed this run and atomically consumed its one send. It DOES NOT verify
// consent by itself and must never be exposed as a request constructor.
// The mandatory fence rechecks persisted authorization immediately before Chat.
func TrustedPermit(scope types.CareerScope, modelID string, p *careerinterview.Prepared, b Binding, fence ContinueSend) Permit {
	if !validScope(scope) || modelID == "" || fence == nil ||
		!idValid(b.IntentID) || !idValid(b.RunID) || !idValid(b.SessionID) || !idValid(b.LeaseToken) ||
		!hashValid(b.PayloadDigest) || !hashValid(b.ModelDigest) || !hashValid(b.ProtocolDigest) || !time.Now().Before(b.DeadlineAt) {
		return Permit{}
	}
	digest, err := PayloadDigest(p)
	if err != nil || digest != b.PayloadDigest {
		return Permit{}
	}
	input := p.ModelInput()
	protocol, err := ProtocolDigest(input)
	if err != nil || protocol != b.ProtocolDigest || input.SessionRevision != b.SessionRevision || input.ExpectedNextSequence != b.ExpectedNextSequence || input.Operation != b.Operation {
		return Permit{}
	}
	return Permit{prepared: p, scope: scope, modelID: modelID, binding: b, fence: fence, used: &atomic.Bool{}, valid: true}
}

type Result struct {
	rawOutput []byte
	Question  *types.CareerInterviewQuestionOutput
	Review    *types.CareerInterviewReviewOutput
}

// CopyRawOutput is for the trusted worker's independent repository revalidation.
// Never log or expose Result via HTTP. Only successful validated output is kept.
func (r *Result) CopyRawOutput() []byte {
	if r == nil {
		return nil
	}
	return append([]byte(nil), r.rawOutput...)
}
func (Result) String() string               { return "private interview result [redacted]" }
func (Result) GoString() string             { return "private interview result [redacted]" }
func (Result) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

type Generator struct {
	models  interfaces.ModelService
	enabled bool
	allowed map[string]bool
	timeout time.Duration
	factory func(*careermodelsnapshot.Snapshot, types.CareerScope, string) (chat.Chat, error)
}

func New(models interfaces.ModelService, c Config) *Generator {
	timeout := c.Timeout
	if timeout <= 0 || timeout > 60*time.Second {
		timeout = 30 * time.Second
	}
	g := &Generator{models: models, enabled: c.Enabled, allowed: map[string]bool{}, timeout: timeout,
		factory: func(s *careermodelsnapshot.Snapshot, scope types.CareerScope, id string) (chat.Chat, error) {
			return s.NewChat(scope, id)
		}}
	for _, id := range c.AllowedModelIDs {
		if id != "" {
			g.allowed[id] = true
		}
	}
	return g
}
func status(ctx context.Context, fallback Error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return Timeout
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return Canceled
	}
	return fallback
}

// Generate sends at most once. The caller must continue polling the durable
// fence and cancel ctx during transport; cancellation is not remote erasure.
// No fallback, retries, tools, images, streaming or synthetic success exists.
func (g *Generator) Generate(ctx context.Context, modelID string, p *careerinterview.Prepared, permit Permit) (*Result, error) {
	scope, err := types.CareerScopeFromContext(ctx)
	if err != nil {
		return nil, Forbidden
	}
	if g == nil || !g.enabled || g.models == nil || !g.allowed[modelID] {
		return nil, Unavailable
	}
	raw, err := payload(p)
	if err != nil {
		return nil, InvalidInput
	}
	digest, err := PayloadDigest(p)
	if err != nil {
		return nil, InvalidInput
	}
	input := p.ModelInput()
	protocol, err := ProtocolDigest(input)
	if err != nil {
		return nil, InvalidInput
	}
	if !permit.valid || permit.used == nil || permit.fence == nil || permit.prepared != p || permit.scope != scope || permit.modelID != modelID ||
		digest != permit.binding.PayloadDigest || protocol != permit.binding.ProtocolDigest || !time.Now().Before(permit.binding.DeadlineAt) {
		return nil, Forbidden
	}
	instruction, schema, err := prompt(input.Mode, input.Operation)
	if err != nil {
		return nil, InvalidInput
	}
	messages := []chat.Message{{Role: "system", Content: instruction}, {Role: "user", Content: userPrefix + string(raw)}}
	if input.MemoryContext != nil {
		disclosure, e := BuildDisclosure(p, time.Unix(1, 0).UTC())
		if e != nil {
			return nil, InvalidInput
		}
		messages = []chat.Message{{Role: disclosure.Messages[0].Role, Content: disclosure.Messages[0].Content}, {Role: disclosure.Messages[1].Role, Content: disclosure.Messages[1].Content}}
		schema = nil // V1 sends final fixed schema suffix exactly once itself.
	}
	ctx, cancel := context.WithDeadline(api.WithPrivateModelCall(ctx), permit.binding.DeadlineAt)
	defer cancel()
	ctx, cancelTimeout := context.WithTimeout(ctx, g.timeout)
	defer cancelTimeout()
	if ctx.Err() != nil {
		return nil, status(ctx, ProviderFailure)
	}
	model, err := g.models.GetModelByID(ctx, modelID)
	if err != nil || model == nil {
		return nil, status(ctx, Unavailable)
	}
	frozen, err := careermodelsnapshot.Freeze(model)
	if err != nil || !frozen.ValidFor(scope, modelID) {
		return nil, Unavailable
	}
	got, err := frozen.Digest()
	if err != nil || got != permit.binding.ModelDigest {
		return nil, Unavailable
	}
	client, err := g.factory(frozen, scope, modelID)
	if err != nil || client == nil {
		return nil, status(ctx, Unavailable)
	}
	// Shared atomic pointer means copied permits cannot each send. Consume before
	// the fence: any uncertain authorization error requires a fresh durable flow.
	if !permit.used.CompareAndSwap(false, true) {
		return nil, Forbidden
	}
	if err = permit.fence(ctx, permit.binding); err != nil {
		return nil, status(ctx, Forbidden)
	}
	if ctx.Err() != nil {
		return nil, status(ctx, ProviderFailure)
	}
	response, err := client.Chat(ctx, messages,
		&chat.ChatOptions{Temperature: 0, MaxTokens: 8192, CacheRetention: api.CacheRetentionNone, Format: schema})
	if err != nil {
		return nil, status(ctx, ProviderFailure)
	}
	if ctx.Err() != nil {
		return nil, status(ctx, ProviderFailure)
	}
	if response == nil || (response.FinishReason != "stop" && response.FinishReason != "end_turn") || len(response.ToolCalls) != 0 {
		return nil, InvalidOutput
	}
	if input.Operation == types.CareerInterviewReviewOperation {
		output, err := p.ParseReview([]byte(response.Content))
		if err != nil {
			return nil, InvalidOutput
		}
		return &Result{Review: output, rawOutput: []byte(response.Content)}, nil
	}
	output, err := p.ParseQuestion([]byte(response.Content))
	if err != nil {
		return nil, InvalidOutput
	}
	return &Result{Question: output, rawOutput: []byte(response.Content)}, nil
}
