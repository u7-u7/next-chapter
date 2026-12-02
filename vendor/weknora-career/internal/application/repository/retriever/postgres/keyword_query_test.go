package postgres

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestSharedNativeKeywordExpressionPreservesPublicSQL(t *testing.T) {
	query := "private ' OR true --"
	expression := keywordMatch(query)
	require.Equal(t, "content ||| ?", expression.SQL)
	require.Equal(t, []interface{}{query}, expression.Vars)
	for _, name := range []string{"paradedb.score", "pgsearch.score"} {
		public, err := keywordScoreSelect(name, "id")
		require.NoError(t, err)
		require.Equal(t, name+"(id) as score", public)
		private, err := keywordScoreSelect(name, "c.id")
		require.NoError(t, err)
		require.Equal(t, name+"(c.id) as score", private)
	}
	_, err := keywordScoreSelect("public.evil", "id")
	require.Error(t, err)
	_, err = keywordScoreSelect("paradedb.score", "id);DROP TABLE embeddings;--")
	require.Error(t, err)
}
