package careeranswer

import (
	"bytes"
	"encoding/json"
)

func fields(raw []byte, keys ...string) (map[string]json.RawMessage, bool) {
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil || len(object) != len(keys) {
		return nil, false
	}
	for _, key := range keys {
		value, ok := object[key]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, false
		}
	}
	return object, true
}
func answerShape(raw []byte) bool {
	f, ok := fields(raw, "status", "claims")
	if !ok {
		return false
	}
	var claims []json.RawMessage
	if json.Unmarshal(f["claims"], &claims) != nil || claims == nil {
		return false
	}
	for _, raw := range claims {
		f, ok := fields(raw, "text", "citations")
		if !ok {
			return false
		}
		var refs []json.RawMessage
		if json.Unmarshal(f["citations"], &refs) != nil || refs == nil {
			return false
		}
		for _, ref := range refs {
			if _, ok := fields(ref, "candidate_id", "start", "end", "quote"); !ok {
				return false
			}
		}
	}
	return true
}

// OutputShapeValid enforces exact required, non-null answer/claim/citation keys.
// It does not establish syntax, candidate bounds, provenance or semantic support.
func OutputShapeValid(raw []byte) bool { return answerShape(raw) }
