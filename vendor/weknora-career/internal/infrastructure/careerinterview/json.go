package careerinterview

import (
	"bytes"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerjson"

	"github.com/Tencent/WeKnora/internal/types"
)

// Preserve the domain's safe errors while sharing syntax/Unicode enforcement.
func checkJSON(raw []byte, max int) error {
	if careerjson.Check(raw, max) != nil {
		return ErrOutput
	}
	return nil
}
func strictDecode(raw []byte, max int, out any) error {
	if careerjson.Decode(raw, max, out) != nil {
		return ErrOutput
	}
	return nil
}
func fields(raw []byte, nullable string, keys ...string) (map[string]json.RawMessage, bool) {
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil || object == nil || len(object) != len(keys) {
		return nil, false
	}
	for _, key := range keys {
		value, ok := object[key]
		if !ok || key != nullable && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, false
		}
	}
	return object, true
}
func listShape(raw []byte, nullable string, keys ...string) bool {
	var rows []json.RawMessage
	if json.Unmarshal(raw, &rows) != nil || rows == nil {
		return false
	}
	for _, row := range rows {
		if _, ok := fields(row, nullable, keys...); !ok {
			return false
		}
	}
	return true
}
func questionShape(raw []byte) bool {
	if checkJSON(raw, types.CareerInterviewMaxOutputBytes) != nil {
		return false
	}
	f, ok := fields(raw, "", "text", "source_references", "answer_references")
	return ok && listShape(f["source_references"], "", "source_id", "start", "end", "quote") && listShape(f["answer_references"], "", "answer_id", "start", "end", "quote")
}
func reviewShape(raw []byte) bool {
	if checkJSON(raw, types.CareerInterviewMaxOutputBytes) != nil {
		return false
	}
	f, ok := fields(raw, "", "rubric_version", "assessment_kind", "dimensions")
	if !ok {
		return false
	}
	var dimensions []json.RawMessage
	if json.Unmarshal(f["dimensions"], &dimensions) != nil || dimensions == nil {
		return false
	}
	for _, raw := range dimensions {
		d, ok := fields(raw, "score", "id", "status", "score", "assessment", "evidence", "improvement")
		if !ok || !listShape(d["evidence"], "", "answer_id", "start", "end", "quote") {
			return false
		}
	}
	return true
}

// ParseInput supports strict trusted-payload loading. It is not a public API for
// granting ownership or permission to send arbitrary client-provided snapshots.
func ParseInput(raw []byte) (*Prepared, error) {
	if checkJSON(raw, types.CareerInterviewMaxInputBytes) != nil {
		return nil, ErrInput
	}
	f, ok := fields(raw, "", "operation", "mode", "session_revision", "expected_next_sequence", "sources", "transcript", "rubric_version")
	if !ok || !listShape(f["sources"], "", "id", "kind", "text") || !listShape(f["transcript"], "", "id", "sequence", "role", "kind", "text") {
		return nil, ErrInput
	}
	var input types.CareerInterviewInput
	if strictDecode(raw, types.CareerInterviewMaxInputBytes, &input) != nil {
		return nil, ErrInput
	}
	return Prepare(input)
}
