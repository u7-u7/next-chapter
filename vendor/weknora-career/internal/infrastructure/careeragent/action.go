package careeragent

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/infrastructure/careeranswer"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerjson"
	"github.com/Tencent/WeKnora/internal/types"
)

type Action struct {
	Tool      string
	Arguments json.RawMessage
	Answer    *careeranswer.Answer
	Evidence  []types.CareerNativeIndexHit
	raw       []byte
}

func (Action) String() string               { return "private research action [redacted]" }
func (Action) GoString() string             { return "private research action [redacted]" }
func (Action) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }
func (a *Action) CopyRaw() []byte {
	if a == nil {
		return nil
	}
	return append([]byte(nil), a.raw...)
}

func (p *Prepared) Parse(raw []byte) (*Action, error) {
	if p == nil || !p.valid || careerjson.Check(raw, MaxOutputBytes) != nil {
		return nil, ErrOutput
	}
	var tag struct {
		Action string `json:"action"`
	}
	if json.Unmarshal(raw, &tag) != nil {
		return nil, ErrOutput
	}
	switch tag.Action {
	case "tool":
		if _, ok := fields(raw, "action", "tool", "arguments"); !ok || p.input.Step >= MaxSteps {
			return nil, ErrOutput
		}
		var value struct {
			Action    string          `json:"action"`
			Tool      string          `json:"tool"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if careerjson.Decode(raw, MaxOutputBytes, &value) != nil || !p.state.bounds(value.Tool, value.Arguments) {
			return nil, ErrOutput
		}
		return &Action{Tool: value.Tool, Arguments: append(json.RawMessage(nil), value.Arguments...), raw: append([]byte(nil), raw...)}, nil
	case "final":
		object, ok := fields(raw, "action", "answer")
		if !ok {
			return nil, ErrOutput
		}
		return p.final(raw, object["answer"])
	default:
		return nil, ErrOutput
	}
}

// A research session may observe up to70 candidates, while each final answer
// references at most10. Remap only validated cited IDs to the existing answer
// validator; never discard unknown fields or fill missing/null quote values.
func (p *Prepared) final(raw, answerRaw []byte) (*Action, error) {
	var value careeranswer.Answer
	if !careeranswer.OutputShapeValid(answerRaw) || careerjson.Decode(answerRaw, MaxOutputBytes, &value) != nil {
		return nil, ErrOutput
	}
	hits := []types.CareerNativeIndexHit{}
	ids := map[string]string{}
	for i := range value.Claims {
		for j := range value.Claims[i].Citations {
			ref := &value.Claims[i].Citations[j]
			candidate := ref.CandidateID
			if !strings.HasPrefix(candidate, "c") {
				return nil, ErrOutput
			}
			n, e := strconv.Atoi(strings.TrimPrefix(candidate, "c"))
			if e != nil || n < 1 || n > len(p.hits) || candidate != fmt.Sprintf("c%d", n) {
				return nil, ErrOutput
			}
			mapped, ok := ids[candidate]
			if !ok {
				if len(hits) >= careeranswer.MaxCandidates {
					return nil, ErrOutput
				}
				hits = append(hits, p.hits[n-1])
				mapped = fmt.Sprintf("c%d", len(hits))
				ids[candidate] = mapped
			}
			ref.CandidateID = mapped
		}
	}
	prepared, e := careeranswer.Prepare(p.state.Question, hits)
	if e != nil {
		return nil, ErrOutput
	}
	canonical, e := json.Marshal(value)
	if e != nil {
		return nil, ErrOutput
	}
	parsed, e := prepared.Parse(canonical)
	if e != nil {
		return nil, ErrOutput
	}
	return &Action{Answer: parsed, Evidence: clone(hits), raw: append([]byte(nil), raw...)}, nil
}

// ValidateOutcome binds a stored local observation to its exact tool command.
// A failure may not carry claims/hits; a successful range read is exactly one
// citation at the requested source and absolute range.
func (state State) validateOutcome(ob Observation) bool {
	if ob.Outcome == "unavailable" {
		return len(ob.Hits) == 0
	}
	switch ob.Tool {
	case SearchTool:
		var a SearchArguments
		_ = json.Unmarshal(ob.Arguments, &a)
		return len(ob.Hits) <= a.Limit
	case ReadTool:
		var a ReadArguments
		_ = json.Unmarshal(ob.Arguments, &a)
		return len(ob.Hits) == 1 && ob.Hits[0].Source == a.Source && ob.Hits[0].Citation.Evidence.Start == a.Start && ob.Hits[0].Citation.Evidence.End == a.End
	case QueryTool:
		return len(ob.Hits) <= 10
	}
	return false
}
