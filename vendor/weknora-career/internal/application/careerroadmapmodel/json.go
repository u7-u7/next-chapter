package careerroadmapmodel

import (
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerjson"
)

// Preserve the domain's safe errors while sharing syntax/Unicode enforcement.
func strictDecode(raw []byte, max int, out any) error {
	if careerjson.Decode(raw, max, out) != nil {
		return InvalidOutput
	}
	return nil
}

// exactShape compares JSON field/array shape with the typed re-encoding. This
// rejects missing, null, and case-insensitively matched Go field names as well
// as unexpected tagged-union fields. Scalar values are validated separately.
func exactShape(raw, canonical []byte) bool {
	var a, b any
	if json.Unmarshal(raw, &a) != nil || json.Unmarshal(canonical, &b) != nil {
		return false
	}
	var equal func(any, any) bool
	equal = func(a, b any) bool {
		if a == nil || b == nil {
			return false
		}
		switch v := b.(type) {
		case map[string]any:
			x, ok := a.(map[string]any)
			if !ok || len(x) != len(v) {
				return false
			}
			for k, z := range v {
				y, ok := x[k]
				if !ok || !equal(y, z) {
					return false
				}
			}
			return true
		case []any:
			x, ok := a.([]any)
			if !ok || len(x) != len(v) {
				return false
			}
			for i := range v {
				if !equal(x[i], v[i]) {
					return false
				}
			}
			return true
		default:
			return true
		}
	}
	return equal(a, b)
}
