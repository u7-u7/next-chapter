package postgres

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestEvaluationMemoryAdapterInputsAndRedaction(t *testing.T) {
	unit := CareerEvaluationMemoryUnit{EvidenceID: uuid.NewString(), MemoryID: uuid.NewString(), Revision: 2, Content: "PRIVATE_CANARY 项目😀é", ContentSHA256: privateTextDigest("PRIVATE_CANARY 项目😀é")}
	query := CareerEvaluationMemoryQuery{CaseID: uuid.NewString(), Text: "PRIVATE_QUERY 项目"}
	require.True(t, evaluationMemoryInputs([]CareerEvaluationMemoryUnit{unit}, []CareerEvaluationMemoryQuery{query}, 1))
	for _, changed := range []CareerEvaluationMemoryUnit{
		{EvidenceID: unit.EvidenceID, MemoryID: unit.MemoryID, Revision: 2, Content: unit.Content, ContentSHA256: privateTextDigest("other")},
		{EvidenceID: unit.EvidenceID, MemoryID: "../foreign", Revision: 2, Content: unit.Content, ContentSHA256: unit.ContentSHA256},
		{EvidenceID: unit.EvidenceID, MemoryID: unit.MemoryID, Revision: 1, Content: unit.Content, ContentSHA256: unit.ContentSHA256},
	} {
		require.False(t, evaluationMemoryInputs([]CareerEvaluationMemoryUnit{changed}, []CareerEvaluationMemoryQuery{query}, 1))
	}
	copy := unit
	copy.EvidenceID = uuid.NewString()
	require.False(t, evaluationMemoryInputs([]CareerEvaluationMemoryUnit{unit, copy}, []CareerEvaluationMemoryQuery{query}, 1), "one memory cannot masquerade as two catalog units")
	for _, text := range []string{strings.Repeat("界", 1001), strings.Repeat("😀", 1025), "", "bad\x00query"} {
		q := query
		q.Text = text
		require.False(t, evaluationMemoryInputs([]CareerEvaluationMemoryUnit{unit}, []CareerEvaluationMemoryQuery{q}, 1))
	}
	require.False(t, evaluationMemoryInputs([]CareerEvaluationMemoryUnit{unit}, []CareerEvaluationMemoryQuery{query, query}, 1))
	require.False(t, evaluationMemoryInputs([]CareerEvaluationMemoryUnit{unit}, []CareerEvaluationMemoryQuery{query}, 2))
	for _, value := range []any{unit, query} {
		raw, e := json.Marshal(value)
		require.NoError(t, e)
		require.Equal(t, "{}", string(raw))
		require.NotContains(t, fmt.Sprintf("%v %#v", value, value), "PRIVATE_")
	}
}

func TestEvaluationMemoryGeneratedSchemaBoundary(t *testing.T) {
	good := evaluationMemorySchemaPrefix + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.True(t, evaluationMemorySchema(good))
	for _, name := range []string{"career_private", "public.memory_units", good + ";DROP SCHEMA public", strings.ToUpper(good), evaluationMemorySchemaPrefix + strings.Repeat("0", 32)} {
		require.False(t, evaluationMemorySchema(name))
	}
	_, e := SearchCareerEvaluationMemoryBatch(nil, nil, nil, 1, nil)
	require.ErrorIs(t, e, ErrPrivateKeywordUnavailable)
}
