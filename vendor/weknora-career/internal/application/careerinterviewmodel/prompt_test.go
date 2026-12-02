package careerinterviewmodel

import (
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPromptContractsHaveDistinctBoundDigests(t *testing.T) {
	seen := map[string]bool{}
	for _, mode := range []string{types.CareerInterviewTechnical, types.CareerInterviewProject, types.CareerInterviewBehavior, types.CareerInterviewHR} {
		for _, op := range []string{types.CareerInterviewQuestionOperation, types.CareerInterviewFollowupOperation, types.CareerInterviewReviewOperation} {
			system, schema, err := prompt(mode, op)
			require.NoError(t, err)
			require.NotEmpty(t, system)
			require.Contains(t, system, "Write questions, assessments and improvements in Simplified Chinese by default; keep every evidence quote exactly in its original language, never translate quotes.")
			require.True(t, json.Valid(schema))
			hash, err := PromptDigest(mode, op)
			require.NoError(t, err)
			require.Len(t, hash, 64)
			require.False(t, seen[hash])
			seen[hash] = true
			same, err := PromptDigest(mode, op)
			require.NoError(t, err)
			require.Equal(t, hash, same)
			schema[0] = '!'
			_, again, err := prompt(mode, op)
			require.NoError(t, err)
			require.True(t, json.Valid(again))
		}
	}
	_, err := PromptDigest("invented", types.CareerInterviewQuestionOperation)
	require.ErrorIs(t, err, InvalidInput)
	_, err = PromptDigest(types.CareerInterviewTechnical, "invented")
	require.ErrorIs(t, err, InvalidInput)
}

func TestQuestionAndReviewSchemasDoNotShareOutputContract(t *testing.T) {
	var q, r map[string]any
	require.NoError(t, json.Unmarshal([]byte(questionSchema), &q))
	require.NoError(t, json.Unmarshal([]byte(reviewSchema), &r))
	require.Equal(t, false, q["additionalProperties"])
	require.Equal(t, false, r["additionalProperties"])
	require.Equal(t, []any{"text", "source_references", "answer_references"}, q["required"])
	require.Equal(t, []any{"rubric_version", "assessment_kind", "dimensions"}, r["required"])
	require.Equal(t, "UNTRUSTED_INTERVIEW_DATA_JSON\n", userPrefix)
}
