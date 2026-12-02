package careerjson

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBoundedStrictJSONSyntaxAndOriginalUnicode(t *testing.T) {
	for _, raw := range []string{`{"a":"😀é"}`, `{"a":"\ud83d\ude00"}`, `{"a":"literal \\ud800"}`, `{"a":"escaped \\\" quote"}`} {
		var value struct {
			A string `json:"a"`
		}
		require.NoError(t, Decode([]byte(raw), 4096, &value))
	}
	for _, raw := range []string{`{"a":1,"a":2}`, `{"a":1,"\u0061":2}`, `{"a":{"n":1,"n":2}}`, `{"a":[{"n":1,"n":2}]}`, `{"a":"\ud800"}`, `{"a":"\udc00"}`, `{"a":"\ud800\u0041"}`, `{"a":"\ud800\ud800"}`, `{"a":"bad\uZZZZ"}`, `{"a":"` + string([]byte{0xff}) + `"}`, `{"a":1} true`, `{"a":1} {}`, strings.Repeat("[", 18) + "0" + strings.Repeat("]", 18)} {
		require.ErrorIs(t, Check([]byte(raw), 4096), ErrInvalid, raw)
	}
	var value struct {
		A string `json:"a"`
	}
	require.ErrorIs(t, Decode([]byte(`{"a":"x","unknown":1}`), 4096, &value), ErrInvalid)
	require.ErrorIs(t, Decode([]byte(`{"a":"x"}`), 3, &value), ErrInvalid)
	require.ErrorIs(t, Check(nil, 4096), ErrInvalid)
	// Syntax validation deliberately does not invent domain-required fields.
	require.NoError(t, Decode([]byte(`{}`), 4096, &value))
}
