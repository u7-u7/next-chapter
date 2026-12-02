// Package careerrewritemodel is an independent, default-off wording operation.
// It reuses native private text transport and validates citation mechanics, never
// semantic equivalence or facts. Durable consent and live gates belong to worker.
package careerrewritemodel

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync/atomic"
	"time"

	composition "github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerrewrite"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type Error = composition.Error

const (
	Unavailable     = composition.Unavailable
	Forbidden       = composition.Forbidden
	InvalidInput    = composition.InvalidInput
	InvalidOutput   = composition.InvalidOutput
	Timeout         = composition.Timeout
	Canceled        = composition.Canceled
	ProviderFailure = composition.ProviderFailure
)

type Config struct {
	Enabled         bool
	AllowedModelIDs []string
	Timeout         time.Duration
}
type Selection = composition.Selection

func Select(ctx context.Context, models interfaces.ModelService, c Config, id string) (*Selection, error) {
	return composition.Select(ctx, models, composition.Config{Enabled: c.Enabled, AllowedModelIDs: append([]string(nil), c.AllowedModelIDs...), Timeout: c.Timeout}, id)
}
func SnapshotDigest(model *types.Model) (string, error) { return composition.SnapshotDigest(model) }

type Permit struct {
	prepared                                          *careerrewrite.Prepared
	scope                                             types.CareerScope
	model, modelDigest, payloadDigest, protocolDigest string
	issuedAt                                          time.Time
	used                                              *atomic.Bool
	valid                                             bool
}

func (Permit) String() string               { return "private rewrite permit [redacted]" }
func (Permit) GoString() string             { return "private rewrite permit [redacted]" }
func (Permit) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }
func hash(s string) bool {
	raw, e := hex.DecodeString(s)
	return e == nil && len(raw) == 32 && s == strings.ToLower(s)
}

// This constructor is internal to the already-consented worker path. It adds a
// process-local single-use fence; it never establishes persisted sending consent.
func TrustedPermitForDigest(scope types.CareerScope, model *types.Model, p *careerrewrite.Prepared, consent bool, modelDigest, protocolDigest string) Permit {
	kind, identifier, ok := strings.Cut(scope.SubjectID, ":")
	principal := types.Principal{Type: kind, ID: identifier}
	if !consent || model == nil || p == nil || scope.TenantID == 0 || !ok || kind != types.PrincipalWebUser || !principal.Valid() || principal.StorageID() != scope.SubjectID || !hash(modelDigest) || !hash(protocolDigest) {
		return Permit{}
	}
	pd, e := PayloadDigest(p)
	if e != nil {
		return Permit{}
	}
	protocol, e := ProtocolDigest(p)
	if e != nil || protocol != protocolDigest {
		return Permit{}
	}
	return Permit{prepared: p, scope: scope, model: model.ID, modelDigest: modelDigest, payloadDigest: pd, protocolDigest: protocol, issuedAt: time.Now(), used: &atomic.Bool{}, valid: true}
}

type Generator struct {
	models  interfaces.ModelService
	config  Config
	factory func(*careermodelsnapshot.Snapshot, types.CareerScope, string) (chat.Chat, error)
}

func New(models interfaces.ModelService, c Config) *Generator {
	c.AllowedModelIDs = append([]string(nil), c.AllowedModelIDs...)
	if c.Timeout == 0 {
		c.Timeout = 30 * time.Second
	}
	if c.Timeout < time.Second || c.Timeout > 60*time.Second {
		c.Enabled = false
	}
	return &Generator{models: models, config: c, factory: func(s *careermodelsnapshot.Snapshot, scope types.CareerScope, id string) (chat.Chat, error) {
		return s.NewChat(scope, id)
	}}
}
func (g *Generator) Generate(ctx context.Context, modelID string, p *careerrewrite.Prepared, permit Permit) (proposal *careerrewrite.Proposal, err error) {
	defer func() {
		if recover() != nil {
			proposal = nil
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
	messages, e := Messages(p)
	if e != nil {
		return nil, e
	}
	pd, e := PayloadDigest(p)
	if e != nil {
		return nil, e
	}
	protocol, e := ProtocolDigest(p)
	if e != nil {
		return nil, e
	}
	if !permit.valid || permit.used == nil || permit.prepared != p || permit.scope != scope || permit.model != modelID || permit.payloadDigest != pd || permit.protocolDigest != protocol || time.Since(permit.issuedAt) > 5*time.Minute {
		return nil, Forbidden
	}
	call, cancel := context.WithTimeout(api.WithPrivateModelCall(ctx), g.config.Timeout)
	defer cancel()
	if call.Err() != nil {
		return nil, callError(call)
	}
	selected, e := g.models.GetModelByID(call, modelID)
	if e != nil || selected == nil {
		return nil, callError(call)
	}
	snapshot, e := careermodelsnapshot.Freeze(selected)
	if e != nil || !snapshot.ValidFor(scope, modelID) {
		return nil, Unavailable
	}
	md, e := snapshot.Digest()
	if e != nil || md != permit.modelDigest {
		return nil, Unavailable
	}
	client, e := g.factory(snapshot, scope, modelID)
	if e != nil || client == nil {
		return nil, Unavailable
	}
	if call.Err() != nil {
		return nil, callError(call)
	}
	if !permit.used.CompareAndSwap(false, true) {
		return nil, Forbidden
	}
	wire := make([]chat.Message, len(messages))
	for i, m := range messages {
		wire[i] = chat.Message{Role: m.Role, Content: m.Content}
	}
	response, e := client.Chat(call, wire, &chat.ChatOptions{Temperature: 0, MaxTokens: 8192, CacheRetention: api.CacheRetentionNone})
	if e != nil || call.Err() != nil {
		return nil, callError(call)
	}
	if response == nil || (response.FinishReason != "stop" && response.FinishReason != "end_turn") || len(response.ToolCalls) > 0 {
		return nil, InvalidOutput
	}
	parsed, e := p.Parse([]byte(response.Content))
	if e != nil {
		return nil, InvalidOutput
	}
	return parsed, nil
}
func callError(ctx context.Context) error {
	if ctx.Err() == context.DeadlineExceeded {
		return Timeout
	}
	if ctx.Err() == context.Canceled {
		return Canceled
	}
	return ProviderFailure
}
func PayloadDigest(p *careerrewrite.Prepared) (string, error) {
	value, e := p.PayloadDigest()
	if e != nil {
		return "", InvalidInput
	}
	return value, nil
}
func copyMessages(v []types.CareerGenerationMessage) []types.CareerGenerationMessage {
	raw, _ := json.Marshal(v)
	var out []types.CareerGenerationMessage
	_ = json.Unmarshal(raw, &out)
	return out
}
