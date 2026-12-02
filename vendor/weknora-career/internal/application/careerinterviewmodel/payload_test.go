package careerinterviewmodel

import (
	"github.com/Tencent/WeKnora/internal/infrastructure/careerinterview"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"testing"
)

func inputFixture() types.CareerInterviewInput {
	return types.CareerInterviewInput{
		Operation: types.CareerInterviewQuestionOperation, Mode: types.CareerInterviewTechnical,
		SessionRevision: 1, ExpectedNextSequence: 1, RubricVersion: types.CareerInterviewRubricVersion,
		Sources:    []types.CareerInterviewSource{{ID: "resume", Kind: "resume", Text: "参与Go项目，未独立负责"}, {ID: "job", Kind: "job", Text: "需要Go经验"}},
		Transcript: []types.CareerInterviewMessage{},
	}
}
func TestPayloadRejectsZeroAndBindsExactInput(t *testing.T) {
	_, err := PayloadDigest(nil)
	require.ErrorIs(t, err, InvalidInput)
	_, err = PayloadDigest(&careerinterview.Prepared{})
	require.ErrorIs(t, err, InvalidInput)
	input := inputFixture()
	p, err := careerinterview.Prepare(input)
	require.NoError(t, err)
	original, err := PayloadDigest(p)
	require.NoError(t, err)
	for _, mutate := range []func(*types.CareerInterviewInput){
		func(i *types.CareerInterviewInput) { i.Mode = types.CareerInterviewHR },
		func(i *types.CareerInterviewInput) { i.SessionRevision++ },
		func(i *types.CareerInterviewInput) { i.Sources[0].Text += "。" },
		func(i *types.CareerInterviewInput) { i.Sources[0].ID = "another" },
		func(i *types.CareerInterviewInput) {
			i.Transcript = []types.CareerInterviewMessage{{ID: "q1", Sequence: 1, Role: "assistant", Kind: "question", Text: "具体职责？"}, {ID: "a1", Sequence: 2, Role: "user", Kind: "answer", Text: "仅协助"}}
			i.ExpectedNextSequence = 3
		},
	} {
		copy := p.ModelInput()
		mutate(&copy)
		next, err := careerinterview.Prepare(copy)
		require.NoError(t, err)
		digest, err := PayloadDigest(next)
		require.NoError(t, err)
		require.NotEqual(t, original, digest)
	}
	input.Sources[0].Text = "外部修改"
	still, err := PayloadDigest(p)
	require.NoError(t, err)
	require.Equal(t, original, still)
}
