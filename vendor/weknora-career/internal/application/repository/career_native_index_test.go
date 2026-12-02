package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestCareerNativeIndexOriginalUnicodeChunks(t *testing.T) {
	text := strings.Repeat("合成😀e\u0301\r\n", 180)
	v := types.CareerNativeAuthorizedSource{Source: types.CareerStructureSource{Text: text}}
	v.Binding.TextSHA256 = structureDigest(text)
	v.Binding.SourceSHA256 = structureDigest("synthetic file bytes")
	v.Source.Basis.SourceSHA256 = v.Binding.SourceSHA256
	chunks, e := nativeIndexOriginalChunks(v)
	require.NoError(t, e)
	require.Greater(t, len(chunks), 1)
	runes := []rune(text)
	covered := 0
	for i, c := range chunks {
		require.Equal(t, string(runes[c.SpanStart:c.SpanEnd]), c.Content)
		require.Equal(t, structureDigest(c.Content), c.ChunkSHA256)
		if i > 0 {
			require.Equal(t, chunks[i-1].SpanEnd-nativeIndexChunkOverlap, c.SpanStart)
		}
		covered = max(covered, c.SpanEnd)
		for _, f := range []string{"%s", "%+v", "%#v"} {
			require.NotContains(t, fmt.Sprintf(f, c), "合成")
		}
		raw, e := json.Marshal(c)
		require.NoError(t, e)
		require.JSONEq(t, "{}", string(raw))
	}
	require.Equal(t, len(runes), covered)
	v.Source.Text = string([]byte{0xff})
	_, e = nativeIndexOriginalChunks(v)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	v.Source.Text = strings.Repeat("x", types.CareerNativeIndexMaxSourceBytes+1)
	_, e = nativeIndexOriginalChunks(v)
	require.ErrorIs(t, e, types.ErrCareerNativeLimit)
	v.Source.Text = ""
	v.Binding.TextSHA256 = structureDigest("")
	chunks, e = nativeIndexOriginalChunks(v)
	require.NoError(t, e)
	require.Empty(t, chunks)
	_, e = NewCareerNativeIndexRepository(nil).Publish(context.Background(), types.CareerNativeIndexPublish{})
	require.ErrorIs(t, e, types.ErrCareerNativeInvalid)
	publication := types.CareerNativeIndexPublication{PolicyID: "opaque", Generation: 1, ChunkCount: 3}
	raw, e := json.Marshal(publication)
	require.NoError(t, e)
	require.NotContains(t, string(raw), "corpus")
}
