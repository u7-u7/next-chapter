package careerroadmapmodel

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"strings"
	"sync/atomic"
	"time"
)

type Binding struct {
	IntentID, RunID, RoadmapID                 string
	BaseRevision                               int64
	ModelDigest, PayloadDigest, ProtocolDigest string
	DeadlineAt                                 time.Time
}
type Fence func(context.Context) (bool, error)
type Permit struct {
	scope   types.CareerScope
	modelID string
	binding Binding
	fence   Fence
	used    *atomic.Bool
	valid   bool
}

func (Permit) String() string   { return "private roadmap permit [redacted]" }
func (Permit) GoString() string { return "private roadmap permit [redacted]" }
func idValid(s string) bool {
	u, e := uuid.Parse(s)
	return e == nil && u != uuid.Nil && u.String() == s
}
func hashValid(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && s == strings.ToLower(s)
}

// TrustedPermit must only be called after the repository durably consumes the
// send. The mandatory fence is live authorization, not a caller-supplied flag.
func TrustedPermit(scope types.CareerScope, modelID string, in types.CareerRoadmapGenerationInput, b Binding, fence Fence) Permit {
	kind, id, ok := strings.Cut(scope.SubjectID, ":")
	p := types.Principal{Type: kind, ID: id}
	if scope.TenantID == 0 || !ok || kind != types.PrincipalWebUser || !p.Valid() || p.StorageID() != scope.SubjectID || modelID == "" || fence == nil || !idValid(b.IntentID) || !idValid(b.RunID) || !idValid(b.RoadmapID) || b.RoadmapID != in.Snapshot.ID || b.BaseRevision != in.Snapshot.Revision || !hashValid(b.ModelDigest) || !hashValid(b.PayloadDigest) || !hashValid(b.ProtocolDigest) || !time.Now().Before(b.DeadlineAt) {
		return Permit{}
	}
	d, e := PayloadDigest(in)
	if e != nil || d != b.PayloadDigest {
		return Permit{}
	}
	d, e = ProtocolDigest(in)
	if e != nil || d != b.ProtocolDigest {
		return Permit{}
	}
	return Permit{scope: scope, modelID: modelID, binding: b, fence: fence, used: &atomic.Bool{}, valid: true}
}

type Result struct {
	Proposal *types.CareerRoadmapPlanContent
}

func (Result) String() string               { return "private roadmap result [redacted]" }
func (Result) GoString() string             { return "private roadmap result [redacted]" }
func (Result) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

type Generator struct {
	models        interfaces.ModelService
	config        Config
	factory       func(*careermodelsnapshot.Snapshot, types.CareerScope, string) (chat.Chat, error)
	watchInterval time.Duration
}

func New(models interfaces.ModelService, c Config) *Generator {
	c.AllowedModelIDs = append([]string(nil), c.AllowedModelIDs...)
	if c.Timeout == 0 {
		c.Timeout = 30 * time.Second
	}
	if c.Timeout < time.Second || c.Timeout > 30*time.Second {
		c.Enabled = false
	}
	return &Generator{models: models, config: c, watchInterval: 250 * time.Millisecond, factory: func(s *careermodelsnapshot.Snapshot, scope types.CareerScope, id string) (chat.Chat, error) {
		return s.NewChat(scope, id)
	}}
}
func callError(ctx context.Context, fallback Error) error {
	if ctx.Err() == context.DeadlineExceeded {
		return Timeout
	}
	if ctx.Err() != nil {
		return Canceled
	}
	return fallback
}
func (g *Generator) Generate(ctx context.Context, modelID string, in types.CareerRoadmapGenerationInput, permit Permit) (result *Result, err error) {
	defer func() {
		if recover() != nil {
			result = nil
			err = ProviderFailure
		}
	}()
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, Forbidden
	}
	if g == nil || !g.config.Enabled || g.models == nil {
		return nil, Unavailable
	}
	allowed := false
	for _, id := range g.config.AllowedModelIDs {
		allowed = allowed || id == modelID
	}
	if !allowed {
		return nil, Unavailable
	}
	// Detach all nested slices before blocking model lookup/transport.
	encoded, e := json.Marshal(in)
	if e != nil {
		return nil, InvalidInput
	}
	var frozenInput types.CareerRoadmapGenerationInput
	if json.Unmarshal(encoded, &frozenInput) != nil {
		return nil, InvalidInput
	}
	in = frozenInput
	messages, e := Messages(in)
	if e != nil {
		return nil, e
	}
	pd, e := PayloadDigest(in)
	if e != nil {
		return nil, e
	}
	protocol, e := ProtocolDigest(in)
	if e != nil {
		return nil, e
	}
	if !permit.valid || permit.used == nil || permit.fence == nil || permit.scope != scope || permit.modelID != modelID || permit.binding.PayloadDigest != pd || permit.binding.ProtocolDigest != protocol || permit.binding.RoadmapID != in.Snapshot.ID || permit.binding.BaseRevision != in.Snapshot.Revision || !time.Now().Before(permit.binding.DeadlineAt) {
		return nil, Forbidden
	}
	ctx, cancel := context.WithDeadline(api.WithPrivateModelCall(ctx), permit.binding.DeadlineAt)
	defer cancel()
	ctx, timeoutCancel := context.WithTimeout(ctx, g.config.Timeout)
	defer timeoutCancel()
	if ctx.Err() != nil {
		return nil, callError(ctx, ProviderFailure)
	}
	m, e := g.models.GetModelByID(ctx, modelID)
	if e != nil || m == nil {
		return nil, callError(ctx, Unavailable)
	}
	frozen, e := careermodelsnapshot.Freeze(m)
	if e != nil || !frozen.ValidFor(scope, modelID) {
		return nil, Unavailable
	}
	d, e := frozen.Digest()
	if e != nil || d != permit.binding.ModelDigest {
		return nil, Unavailable
	}
	client, e := g.factory(frozen, scope, modelID)
	if e != nil || client == nil {
		return nil, Unavailable
	}
	if !permit.used.CompareAndSwap(false, true) {
		return nil, Forbidden
	}
	ok, e := permit.fence(ctx)
	if e != nil || !ok {
		return nil, callError(ctx, Forbidden)
	}
	if ctx.Err() != nil {
		return nil, callError(ctx, ProviderFailure)
	}
	// Poll only authorization, never the provider. A failed/uncertain fence stops
	// local transport; it cannot erase bytes already delivered remotely.
	done := make(chan struct{})
	watchDone := make(chan struct{})
	var revoked atomic.Bool
	go func() {
		defer close(watchDone)
		defer func() {
			if recover() != nil {
				revoked.Store(true)
				cancel()
			}
		}()
		ticker := time.NewTicker(g.watchInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				ok, e := permit.fence(ctx)
				if e != nil || !ok {
					revoked.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	defer func() { cancel(); close(done); <-watchDone }()
	wire := make([]chat.Message, len(messages))
	for i, m := range messages {
		wire[i] = chat.Message{Role: m.Role, Content: m.Content}
	}
	response, e := client.Chat(ctx, wire, &chat.ChatOptions{Temperature: 0, MaxTokens: 8192, CacheRetention: api.CacheRetentionNone})
	if revoked.Load() {
		return nil, Forbidden
	}
	if e != nil || ctx.Err() != nil {
		return nil, callError(ctx, ProviderFailure)
	}
	ok, e = permit.fence(ctx)
	if e != nil || !ok {
		return nil, callError(ctx, Forbidden)
	}
	if response == nil || (response.FinishReason != "stop" && response.FinishReason != "end_turn") || len(response.ToolCalls) != 0 {
		return nil, InvalidOutput
	}
	out, e := ValidateOutput(in, []byte(response.Content))
	if e != nil {
		return nil, e
	}
	return &Result{Proposal: out}, nil
}
