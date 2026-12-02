// Package careeragent validates bounded private research actions and observed
// evidence. It grants no ACL, transmission consent, execution or semantic truth.
package careeragent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/Tencent/WeKnora/internal/infrastructure/careeranswer"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerjson"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

const Version = "private-knowledge-research-v1"
const MaxSteps = 8
const MaxCandidates = 70
const MaxInputBytes = 256 * 1024
const MaxOutputBytes = 32 * 1024

var ErrInput = errors.New("invalid private research state")
var ErrOutput = errors.New("invalid private research action")

// Source and Observation are trusted server snapshots, never public write DTOs.
type Source struct {
	PolicyID   string                     `json:"policy_id"`
	Generation int64                      `json:"generation"`
	Basis      types.CareerStructureBasis `json:"basis"`
	Runes      int                        `json:"runes"`
}
type Hit struct {
	Source   int                        `json:"source"`
	Citation types.CareerNativeIndexHit `json:"citation"`
}
type Observation struct {
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Outcome   string          `json:"outcome"`
	Hits      []Hit           `json:"hits"`
}
type State struct {
	Question     string        `json:"question"`
	Sources      []Source      `json:"sources"`
	QueryIDs     []string      `json:"query_ids"`
	Observations []Observation `json:"observations"`
}
type CatalogSource struct {
	Source int    `json:"source"`
	Kind   string `json:"kind"`
	Runes  int    `json:"runes"`
}
type Candidate struct {
	ID     string `json:"id"`
	Source int    `json:"source"`
	Kind   string `json:"kind"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
	Text   string `json:"text"`
}
type Observed struct {
	Step         int             `json:"step"`
	Tool         string          `json:"tool"`
	Arguments    json.RawMessage `json:"arguments"`
	Outcome      string          `json:"outcome"`
	CandidateIDs []string        `json:"candidate_ids"`
}
type Input struct {
	Version      string                     `json:"version"`
	Question     string                     `json:"question"`
	Step         int                        `json:"step"`
	MaxSteps     int                        `json:"max_steps"`
	Sources      []CatalogSource            `json:"sources"`
	QueryCount   int                        `json:"query_count"`
	Tools        []types.FunctionDefinition `json:"tools"`
	Observations []Observed                 `json:"observations"`
	Candidates   []Candidate                `json:"candidates"`
}
type Prepared struct {
	state State
	input Input
	hits  []types.CareerNativeIndexHit
	valid bool
}

func (Prepared) String() string   { return "private research input [redacted]" }
func (Prepared) GoString() string { return "private research input [redacted]" }
func hash(raw []byte) string      { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }
func id(s string) bool            { v, e := uuid.Parse(s); return e == nil && v != uuid.Nil && v.String() == s }
func clone[T any](in T) T {
	raw, _ := json.Marshal(in)
	var out T
	_ = json.Unmarshal(raw, &out)
	return out
}

func (state State) bounds(tool string, args json.RawMessage) bool {
	if ValidateArguments(tool, args) != nil {
		return false
	}
	switch tool {
	case ReadTool:
		var a ReadArguments
		_ = json.Unmarshal(args, &a)
		return a.Source <= len(state.Sources) && a.End <= state.Sources[a.Source-1].Runes
	case QueryTool:
		var a QueryArguments
		_ = json.Unmarshal(args, &a)
		return a.Query <= len(state.QueryIDs)
	}
	return true
}
func validSource(s Source) bool {
	return id(s.PolicyID) && s.Generation == 1 && s.Runes >= 1 && s.Runes <= 1024*1024 && careeranswer.ValidBasis(s.Basis)
}
func hitIdentity(h types.CareerNativeIndexHit) string {
	raw, _ := json.Marshal([]any{h.PolicyID, h.Generation, h.Source, h.Evidence.Start, h.Evidence.End, h.Evidence.QuoteSHA256})
	return hash(raw)
}

func Prepare(state State) (*Prepared, error) {
	if _, e := careeranswer.Prepare(state.Question, []types.CareerNativeIndexHit{}); e != nil || state.Sources == nil || state.QueryIDs == nil || len(state.Sources) < 1 || len(state.Sources) > 20 || len(state.QueryIDs) > 20 || state.Observations == nil || len(state.Observations) >= MaxSteps {
		return nil, ErrInput
	}
	in := Input{Version: Version, Question: state.Question, Step: len(state.Observations) + 1, MaxSteps: MaxSteps, Sources: []CatalogSource{}, QueryCount: len(state.QueryIDs), Tools: Definitions(len(state.QueryIDs) > 0), Observations: []Observed{}, Candidates: []Candidate{}}
	seen := map[string]bool{}
	for i, s := range state.Sources {
		if !validSource(s) || seen[s.PolicyID] {
			return nil, ErrInput
		}
		seen[s.PolicyID] = true
		in.Sources = append(in.Sources, CatalogSource{Source: i + 1, Kind: s.Basis.DocumentKind, Runes: s.Runes})
	}
	queries := map[string]bool{}
	for _, query := range state.QueryIDs {
		if !id(query) || queries[query] {
			return nil, ErrInput
		}
		queries[query] = true
	}
	indices := map[string]string{}
	hits := []types.CareerNativeIndexHit{}
	for i, ob := range state.Observations {
		if !state.bounds(ob.Tool, ob.Arguments) || !state.validateOutcome(ob) || ob.Hits == nil || len(ob.Hits) > 10 || ob.Outcome != "success" && ob.Outcome != "unavailable" || ob.Outcome == "unavailable" && len(ob.Hits) > 0 {
			return nil, ErrInput
		}
		observed := Observed{Step: i + 1, Tool: ob.Tool, Arguments: append(json.RawMessage(nil), ob.Arguments...), Outcome: ob.Outcome, CandidateIDs: []string{}}
		for _, h := range ob.Hits {
			if h.Source < 1 || h.Source > len(state.Sources) {
				return nil, ErrInput
			}
			source := state.Sources[h.Source-1]
			c := h.Citation
			if c.PolicyID != source.PolicyID || c.Generation != source.Generation || !reflect.DeepEqual(c.Source, source.Basis) || c.Evidence.End > source.Runes {
				return nil, ErrInput
			}
			if _, e := careeranswer.Prepare(state.Question, []types.CareerNativeIndexHit{c}); e != nil {
				return nil, ErrInput
			}
			identity := hitIdentity(c)
			candidate, exists := indices[identity]
			if !exists {
				if len(hits) >= MaxCandidates {
					return nil, ErrInput
				}
				hits = append(hits, c)
				candidate = fmt.Sprintf("c%d", len(hits))
				indices[identity] = candidate
				in.Candidates = append(in.Candidates, Candidate{ID: candidate, Source: h.Source, Kind: c.Source.DocumentKind, Start: c.Evidence.Start, End: c.Evidence.End, Text: c.Evidence.Quote})
			}
			for _, prior := range observed.CandidateIDs {
				if prior == candidate {
					return nil, ErrInput
				}
			}
			observed.CandidateIDs = append(observed.CandidateIDs, candidate)
		}
		in.Observations = append(in.Observations, observed)
	}
	raw, e := json.Marshal(in)
	if e != nil || len(raw) > MaxInputBytes {
		return nil, ErrInput
	}
	ownedRaw, e := json.Marshal(state)
	if e != nil || len(ownedRaw) > 1024*1024 {
		return nil, ErrInput
	}
	return &Prepared{state: clone(state), input: clone(in), hits: clone(hits), valid: true}, nil
}
func (p *Prepared) State() State {
	if p == nil || !p.valid {
		return State{}
	}
	return clone(p.state)
}
func (p *Prepared) ModelInput() Input {
	if p == nil || !p.valid {
		return Input{}
	}
	return clone(p.input)
}
func (p *Prepared) EvidenceDigest() (string, error) {
	if p == nil || !p.valid {
		return "", ErrInput
	}
	raw, e := json.Marshal(p.state)
	if e != nil {
		return "", ErrInput
	}
	return hash(raw), nil
}

// Advance records only an action selected by the model plus a server-observed
// local result. It does not execute a tool or grant its authority.
func (p *Prepared) Advance(action *Action, outcome string, hits []Hit) (*Prepared, error) {
	if p == nil || !p.valid || action == nil || action.Tool == "" {
		return nil, ErrInput
	}
	parsed, e := p.Parse(action.raw)
	if e != nil || parsed.Tool != action.Tool || !reflect.DeepEqual(parsed.Arguments, action.Arguments) {
		return nil, ErrInput
	}
	state := p.State()
	state.Observations = append(state.Observations, Observation{Tool: parsed.Tool, Arguments: parsed.Arguments, Outcome: outcome, Hits: hits})
	return Prepare(state)
}
func ParseState(raw []byte) (*Prepared, error) {
	var state State
	if careerjson.Decode(raw, 1024*1024, &state) != nil {
		return nil, ErrInput
	}
	return Prepare(state)
}
