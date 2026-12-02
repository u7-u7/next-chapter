package careeragent

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerjson"
	"github.com/Tencent/WeKnora/internal/types"
)

const SearchTool = "career_search_private_sources"
const ReadTool = "career_read_private_range"
const QueryTool = "career_read_confirmed_query"

type SearchArguments struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}
type ReadArguments struct {
	Source int `json:"source"`
	Start  int `json:"start"`
	End    int `json:"end"`
}
type QueryArguments struct {
	Query int `json:"query"`
}

func fields(raw []byte, keys ...string) (map[string]json.RawMessage, bool) {
	if careerjson.Check(raw, MaxOutputBytes) != nil {
		return nil, false
	}
	var v map[string]json.RawMessage
	if json.Unmarshal(raw, &v) != nil || len(v) != len(keys) {
		return nil, false
	}
	for _, k := range keys {
		x, ok := v[k]
		if !ok || bytes.Equal(bytes.TrimSpace(x), []byte("null")) {
			return nil, false
		}
	}
	return v, true
}
func ValidateArguments(name string, raw json.RawMessage) error {
	if len(raw) > 16384 {
		return ErrOutput
	}
	switch name {
	case SearchTool:
		var a SearchArguments
		_, ok := fields(raw, "query", "limit")
		if !ok || careerjson.Decode(raw, 16384, &a) != nil || !utf8.ValidString(a.Query) || strings.TrimSpace(a.Query) == "" || strings.ContainsRune(a.Query, 0) || utf8.RuneCountInString(a.Query) > 1000 || a.Limit < 1 || a.Limit > 10 {
			return ErrOutput
		}
	case ReadTool:
		var a ReadArguments
		_, ok := fields(raw, "source", "start", "end")
		if !ok || careerjson.Decode(raw, 16384, &a) != nil || a.Source < 1 || a.Source > 20 || a.Start < 0 || a.End <= a.Start || a.End-a.Start > 512 {
			return ErrOutput
		}
	case QueryTool:
		var a QueryArguments
		_, ok := fields(raw, "query")
		if !ok || careerjson.Decode(raw, 16384, &a) != nil || a.Query < 1 || a.Query > 20 {
			return ErrOutput
		}
	default:
		return ErrOutput
	}
	return nil
}
func Definitions(queries bool) []types.FunctionDefinition {
	out := []types.FunctionDefinition{{Name: ReadTool, Description: "Read at most512 Unicode code points from a server-selected source number (1-based), with original absolute [start,end) range and locations. No paths or URLs.", Parameters: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["source","start","end"],"properties":{"source":{"type":"integer","minimum":1,"maximum":20},"start":{"type":"integer","minimum":0},"end":{"type":"integer","minimum":1}}}`)}}
	if queries {
		out = append(out, types.FunctionDefinition{Name: QueryTool, Description: "Read an already confirmed private vector/hybrid query by its fixed 1-based query number. Never creates or resends embedding.", Parameters: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["query"],"properties":{"query":{"type":"integer","minimum":1,"maximum":20}}}`)})
	}
	out = append(out, types.FunctionDefinition{Name: SearchTool, Description: "Search only the server-selected private Career sources. Returns exact original citations. Local keyword search; no model or embedding call.", Parameters: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["query","limit"],"properties":{"query":{"type":"string","minLength":1,"maxLength":1000},"limit":{"type":"integer","minimum":1,"maximum":10}}}`)})
	return out
}
