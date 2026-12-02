package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeragent"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const CareerAgentSearchTool = careeragent.SearchTool
const CareerAgentReadTool = careeragent.ReadTool
const CareerAgentQueryTool = careeragent.QueryTool

var ErrCareerAgentTool = errors.New("private career tool unavailable")

type CareerAgentTools struct {
	knowledge interfaces.CareerKnowledgeService
	ranges    interfaces.CareerKnowledgeRangeRepository
	queries   interfaces.CareerVectorQueryService
}

func NewCareerAgentTools(k interfaces.CareerKnowledgeService, r interfaces.CareerKnowledgeRangeRepository, q interfaces.CareerVectorQueryService) *CareerAgentTools {
	return &CareerAgentTools{k, r, q}
}

type careerAgentPin struct {
	selection types.CareerKnowledgeSearchSelection
	basis     types.CareerStructureBasis
}
type CareerPrivateToolSet struct {
	factory  *CareerAgentTools
	owner    types.CareerScope
	pins     []careerAgentPin
	queryIDs []string
	registry *tools.ToolRegistry
}

func (CareerPrivateToolSet) String() string               { return "private career tool set [redacted]" }
func (CareerPrivateToolSet) GoString() string             { return "private career tool set [redacted]" }
func (CareerPrivateToolSet) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

// Bind freezes a server-owned source/query selection for one authenticated
// owner. It is not an HTTP constructor or provider-send consent. Every actual
// tool execution rechecks all pins before and after the local repository call.
func (f *CareerAgentTools) Bind(ctx context.Context, selections []types.CareerKnowledgeSearchSelection, queryIDs []string) (*CareerPrivateToolSet, error) {
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if f == nil || f.knowledge == nil || f.ranges == nil || len(selections) < 1 || len(selections) > 20 || len(queryIDs) > 20 {
		return nil, ErrCareerAgentTool
	}
	s := &CareerPrivateToolSet{factory: f, owner: scope, pins: []careerAgentPin{}, queryIDs: append([]string(nil), queryIDs...), registry: tools.NewToolRegistry()}
	if e = s.bindSources(ctx, selections); e != nil {
		return nil, e
	}
	if e = s.bindQueries(ctx); e != nil {
		return nil, e
	}
	s.install()
	return s, nil
}
func (s *CareerPrivateToolSet) bindSources(ctx context.Context, selections []types.CareerKnowledgeSearchSelection) error {
	seen := map[string]bool{}
	for _, selection := range selections {
		if e := structureIdentity(ctx, selection.PolicyID); e != nil {
			return e
		}
		if selection.Generation != 1 || seen[selection.PolicyID] {
			return ErrCareerAgentTool
		}
		seen[selection.PolicyID] = true
		v, e := s.factory.knowledge.Source(ctx, selection.PolicyID)
		if e != nil {
			return e
		}
		if v == nil || v.Source == nil || v.Authority != "authorized" || v.Status != "active" || v.Generation != 1 {
			return ErrCareerAgentTool
		}
		raw, _ := json.Marshal(v.Source)
		var basis types.CareerStructureBasis
		if json.Unmarshal(raw, &basis) != nil {
			return ErrCareerAgentTool
		}
		s.pins = append(s.pins, careerAgentPin{selection, basis})
	}
	return nil
}
func (s *CareerPrivateToolSet) bindQueries(ctx context.Context) error {
	seen := map[string]bool{}
	for _, id := range s.queryIDs {
		if e := structureIdentity(ctx, id); e != nil {
			return e
		}
		if seen[id] {
			return ErrCareerAgentTool
		}
		seen[id] = true
		if _, e := s.query(ctx, id); e != nil {
			return e
		}
	}
	return nil
}
func (s *CareerPrivateToolSet) install() {
	s.registry.SetExecutionGuard(func(ctx context.Context, _ types.Tool) error { return s.authorize(ctx) })
	for _, definition := range careeragent.Definitions(len(s.queryIDs) > 0) {
		name := definition.Name
		var execute func(context.Context, json.RawMessage) (*types.ToolResult, error)
		switch name {
		case CareerAgentSearchTool:
			execute = s.search
		case CareerAgentReadTool:
			execute = s.read
		case CareerAgentQueryTool:
			execute = s.readQuery
		}
		s.registry.RegisterTool(tools.NewPrivateReadTool(name, definition.Description, definition.Parameters, func(raw json.RawMessage) error { return careeragent.ValidateArguments(name, raw) }, execute))
	}
}
func (s *CareerPrivateToolSet) Definitions() []types.FunctionDefinition {
	if s == nil || s.registry == nil {
		return nil
	}
	return s.registry.GetModelFunctionDefinitions()
}
func (s *CareerPrivateToolSet) Execute(ctx context.Context, name string, args json.RawMessage) (*types.ToolResult, error) {
	if s == nil || s.registry == nil || ctx == nil {
		return nil, ErrCareerAgentTool
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, e := s.registry.ExecutePrivateTool(api.WithPrivateModelCall(ctx), name, args)
	if e != nil {
		return nil, ErrCareerAgentTool
	}
	return out, nil
}
func (s *CareerPrivateToolSet) authorize(ctx context.Context) error {
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil || scope != s.owner {
		return ErrCareerAgentTool
	}
	for _, pin := range s.pins {
		v, e := s.factory.knowledge.Source(ctx, pin.selection.PolicyID)
		if e != nil || v == nil || v.Source == nil || v.Authority != "authorized" || v.Status != "active" || v.Generation != pin.selection.Generation || !reflect.DeepEqual(pin.basis, *v.Source) {
			return ErrCareerAgentTool
		}
	}
	return nil
}

type careerAgentSearch = careeragent.SearchArguments
type careerAgentRange = careeragent.ReadArguments
type careerAgentQuery = careeragent.QueryArguments

type careerAgentCitation struct {
	Source   int                        `json:"source"`
	Citation types.CareerNativeIndexHit `json:"citation"`
}

func (s *CareerPrivateToolSet) citation(h types.CareerNativeIndexHit) (careerAgentCitation, error) {
	e := h.Evidence
	if e.Start < 0 || e.End <= e.Start || e.End-e.Start > 512 || !utf8.ValidString(e.Quote) || utf8.RuneCountInString(e.Quote) != e.End-e.Start || careerstructure.SHA256(e.Quote) != e.QuoteSHA256 || math.IsNaN(h.Score) || math.IsInf(h.Score, 0) {
		return careerAgentCitation{}, ErrCareerAgentTool
	}
	for i, p := range s.pins {
		if h.PolicyID == p.selection.PolicyID && h.Generation == p.selection.Generation && reflect.DeepEqual(h.Source, p.basis) {
			return careerAgentCitation{Source: i + 1, Citation: h}, nil
		}
	}
	return careerAgentCitation{}, ErrCareerAgentTool
}
func agentToolOutput(value any) (*types.ToolResult, error) {
	raw, e := json.Marshal(value)
	if e != nil || len(raw) > tools.PrivateToolMaxOutputBytes {
		return nil, ErrCareerAgentTool
	}
	return &types.ToolResult{Success: true, Output: string(raw)}, nil
}
func (s *CareerPrivateToolSet) search(ctx context.Context, raw json.RawMessage) (*types.ToolResult, error) {
	var a careerAgentSearch
	if json.Unmarshal(raw, &a) != nil {
		return nil, ErrCareerAgentTool
	}
	selected := make([]types.CareerKnowledgeSearchSelection, len(s.pins))
	for i, p := range s.pins {
		selected[i] = p.selection
	}
	hits, e := s.factory.knowledge.Search(ctx, types.CareerKnowledgeSearch{Selections: selected, Query: a.Query, TopK: a.Limit})
	if e != nil {
		return nil, ErrCareerAgentTool
	}
	if len(hits) > a.Limit {
		return nil, ErrCareerAgentTool
	}
	out := make([]careerAgentCitation, 0, len(hits))
	for _, h := range hits {
		c, e := s.citation(h)
		if e != nil {
			return nil, e
		}
		out = append(out, c)
	}
	return agentToolOutput(struct {
		Hits []careerAgentCitation `json:"hits"`
	}{out})
}
func (s *CareerPrivateToolSet) read(ctx context.Context, raw json.RawMessage) (*types.ToolResult, error) {
	var a careerAgentRange
	if json.Unmarshal(raw, &a) != nil || a.Source < 1 || a.Source > len(s.pins) {
		return nil, ErrCareerAgentTool
	}
	pin := s.pins[a.Source-1]
	h, e := s.factory.ranges.Read(ctx, pin.selection.PolicyID, pin.selection.Generation, a.Start, a.End)
	if e != nil || h == nil {
		return nil, ErrCareerAgentTool
	}
	c, e := s.citation(*h)
	if e != nil {
		return nil, e
	}
	return agentToolOutput(c)
}
func (s *CareerPrivateToolSet) query(ctx context.Context, id string) ([]careerAgentCitation, error) {
	if s.factory.queries == nil {
		return nil, ErrCareerAgentTool
	}
	v, e := s.factory.queries.Result(ctx, id)
	if e != nil || v == nil || !v.Available || v.Query.ID != id || v.Query.Status != "succeeded" || (v.Query.Mode != "vector" && v.Query.Mode != "hybrid") || len(v.Query.Selections) < 1 || len(v.Query.Selections) > 20 || len(v.Query.Sources) != len(v.Query.Selections) || len(v.Hits) > 10 {
		return nil, ErrCareerAgentTool
	}
	for i, selected := range v.Query.Selections {
		found := false
		for _, pin := range s.pins {
			if selected == pin.selection && reflect.DeepEqual(v.Query.Sources[i], pin.basis) {
				found = true
				break
			}
		}
		if !found {
			return nil, ErrCareerAgentTool
		}
	}
	out := make([]careerAgentCitation, 0, len(v.Hits))
	for _, h := range v.Hits {
		c, e := s.citation(h.Citation)
		if e != nil {
			return nil, e
		}
		out = append(out, c)
	}
	return out, nil
}
func (s *CareerPrivateToolSet) readQuery(ctx context.Context, raw json.RawMessage) (*types.ToolResult, error) {
	var a careerAgentQuery
	if json.Unmarshal(raw, &a) != nil || a.Query < 1 || a.Query > len(s.queryIDs) {
		return nil, ErrCareerAgentTool
	}
	hits, e := s.query(ctx, s.queryIDs[a.Query-1])
	if e != nil {
		return nil, e
	}
	return agentToolOutput(struct {
		Hits []careerAgentCitation `json:"hits"`
	}{hits})
}
