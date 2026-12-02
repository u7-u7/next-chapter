package careerdiagnosismodel

import (
	"context"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerdiagnosis"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"sync/atomic"
	"time"
)

type Config struct {
	Enabled         bool
	AllowedModelIDs []string
	Timeout         time.Duration
}
type Selection struct {
	Model    *types.Model                `json:"-"`
	Digest   string                      `json:"-"`
	Choice   types.CareerDiagnosisChoice `json:"choice"`
	snapshot *careermodelsnapshot.Snapshot
}

func (Selection) String() string   { return "private diagnosis model selection [redacted]" }
func (Selection) GoString() string { return "private diagnosis model selection [redacted]" }
func allowed(c Config, id string) bool {
	if !c.Enabled || id == "" || (c.Timeout != 0 && (c.Timeout < time.Second || c.Timeout > 60*time.Second)) {
		return false
	}
	for _, v := range c.AllowedModelIDs {
		if v == id {
			return true
		}
	}
	return false
}
func profile(s *careermodelsnapshot.Snapshot) (types.CareerDiagnosisProfile, error) {
	var out types.CareerDiagnosisProfile
	window, output, e := s.TextLimits()
	if e != nil {
		return out, types.ErrCareerDiagnosisUnavailable
	}
	output = min(output, 2048)
	maximum := min(131072, window-output-1024)
	core := min(16384, (maximum-8192)/7)
	core = core / 256 * 256
	out = types.CareerDiagnosisProfile{ContextWindow: window, MaxInputBytes: maximum, CoreBytes: core, MaxOutputTokens: output}
	if careerdiagnosis.ValidateProfile(out) != nil {
		return types.CareerDiagnosisProfile{}, types.ErrCareerDiagnosisUnavailable
	}
	return out, nil
}
func Select(ctx context.Context, models interfaces.ModelService, c Config, id string) (*Selection, error) {
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, types.ErrCareerForbidden
	}
	if models == nil || !allowed(c, id) {
		return nil, types.ErrCareerDiagnosisUnavailable
	}
	m, e := models.GetModelByID(api.WithPrivateModelCall(ctx), id)
	if e != nil || m == nil {
		return nil, types.ErrCareerDiagnosisUnavailable
	}
	frozen, e := careermodelsnapshot.Freeze(m)
	if e != nil {
		return nil, types.ErrCareerDiagnosisUnavailable
	}
	disclosure, e := frozen.Disclosure(scope, id)
	if e != nil {
		return nil, types.ErrCareerDiagnosisUnavailable
	}
	p, e := profile(frozen)
	if e != nil {
		return nil, e
	}
	return &Selection{Model: m, Digest: disclosure.Digest, snapshot: frozen, Choice: types.CareerDiagnosisChoice{ID: id, Provider: disclosure.Provider, ModelName: disclosure.ModelName, Destination: disclosure.Destination, Profile: p}}, nil
}

type Permit struct {
	scope                                       types.CareerScope
	model, payload, modelDigest, protocolDigest string
	issued                                      time.Time
	used                                        *atomic.Bool
}

func (Permit) String() string               { return "private diagnosis permit [redacted]" }
func (Permit) GoString() string             { return "private diagnosis permit [redacted]" }
func (Permit) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }
func TrustedPermitForDigest(scope types.CareerScope, model *types.Model, in *types.CareerDiagnosisInput, modelDigest, protocol string, consented bool) Permit {
	if !consented || model == nil || in == nil || scope.TenantID == 0 {
		return Permit{}
	}
	frozen, e := careermodelsnapshot.Freeze(model)
	if e != nil || !frozen.ValidFor(scope, model.ID) {
		return Permit{}
	}
	md, e := frozen.Digest()
	if e != nil || md != modelDigest {
		return Permit{}
	}
	pd, e := ProtocolDigest(in)
	if e != nil || pd != protocol {
		return Permit{}
	}
	return Permit{scope: scope, model: model.ID, payload: pd, modelDigest: md, protocolDigest: pd, issued: time.Now(), used: &atomic.Bool{}}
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
func (g *Generator) Generate(ctx context.Context, id string, in *types.CareerDiagnosisInput, source *types.CareerDiagnosisSource, permit Permit) (result *types.CareerDiagnosisResult, err error) {
	defer func() {
		if recover() != nil {
			result = nil
			err = types.ErrCareerDiagnosisUnavailable
		}
	}()
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, types.ErrCareerForbidden
	}
	if g == nil || g.models == nil || !allowed(g.config, id) {
		return nil, types.ErrCareerDiagnosisUnavailable
	}
	if careerdiagnosis.ValidateInput(in, source) != nil {
		return nil, types.ErrCareerDiagnosisInvalid
	}
	digest, e := ProtocolDigest(in)
	if e != nil {
		return nil, e
	}
	if permit.used == nil || permit.scope != scope || permit.model != id || permit.payload != digest || permit.protocolDigest != digest || time.Since(permit.issued) > 5*time.Minute {
		return nil, types.ErrCareerForbidden
	}
	call, cancel := context.WithTimeout(api.WithPrivateModelCall(ctx), g.config.Timeout)
	defer cancel()
	selected, e := Select(call, g.models, g.config, id)
	if e != nil {
		return nil, e
	}
	if selected.Digest != permit.modelDigest {
		return nil, types.ErrCareerDiagnosisUnavailable
	}
	if e = Fits(in, selected.Choice.Profile); e != nil {
		return nil, e
	}
	// Use the exact frozen registry generation whose digest and limits were
	// checked by Select; a second Freeze here could adopt a changed destination.
	frozen := selected.snapshot
	if frozen == nil {
		return nil, types.ErrCareerDiagnosisUnavailable
	}
	client, e := g.factory(frozen, scope, id)
	if e != nil || client == nil {
		return nil, types.ErrCareerDiagnosisUnavailable
	}
	messages, e := Messages(in)
	if e != nil {
		return nil, e
	}
	if call.Err() != nil {
		return nil, call.Err()
	}
	if !permit.used.CompareAndSwap(false, true) {
		return nil, types.ErrCareerForbidden
	}
	wire := make([]chat.Message, len(messages))
	for i, m := range messages {
		wire[i] = chat.Message{Role: m.Role, Content: m.Content}
	}
	response, e := client.Chat(call, wire, &chat.ChatOptions{Temperature: 0, MaxTokens: selected.Choice.Profile.MaxOutputTokens, CacheRetention: api.CacheRetentionNone})
	if e != nil || call.Err() != nil {
		if call.Err() != nil {
			return nil, call.Err()
		}
		return nil, types.ErrCareerDiagnosisUnavailable
	}
	if response == nil || (response.FinishReason != "stop" && response.FinishReason != "end_turn") || len(response.ToolCalls) != 0 {
		return nil, types.ErrCareerDiagnosisInvalid
	}
	return careerdiagnosis.Validate(in, []byte(response.Content), source)
}
