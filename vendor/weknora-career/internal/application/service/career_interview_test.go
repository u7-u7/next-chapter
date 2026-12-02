package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

type interviewRepoDouble struct {
	interfaces.CareerInterviewRepository
	creates, answers int
	create           types.CareerInterviewCreate
	answer           types.CareerInterviewAnswer
}

func (r *interviewRepoDouble) Create(_ context.Context, in types.CareerInterviewCreate) (*types.CareerInterviewView, error) {
	r.creates++
	r.create = in
	return &types.CareerInterviewView{Session: types.CareerInterviewSession{Status: "draft"}, Messages: []types.CareerInterviewMessage{}}, nil
}
func (r *interviewRepoDouble) Answer(_ context.Context, _ string, in types.CareerInterviewAnswer) (*types.CareerInterviewAnswerResult, error) {
	r.answers++
	r.answer = in
	return &types.CareerInterviewAnswerResult{Session: types.CareerInterviewSession{Status: "ended"}}, nil
}
func TestCareerInterviewServiceScopeInputsAndReplay(t *testing.T) {
	_, ctx, _ := compositionFixture()
	r := &interviewRepoDouble{}
	s := NewCareerInterviewService(r)
	key := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	in := types.CareerInterviewCreateWrite{Mode: "tech", ResumeStructureID: uuid.NewString(), ResumeRevision: 1, JobStructureID: uuid.NewString(), JobRevision: 1, IdempotencyKey: key}
	got, e := s.Create(ctx, in)
	require.NoError(t, e)
	require.Equal(t, "draft", got.Session.Status)
	require.Empty(t, got.Messages)
	require.Len(t, r.create.RequestKey, 64)
	require.NotEqual(t, key, r.create.RequestKey)
	bad := in
	bad.ResumeRevision = types.CareerStructureMaxRevisions + 1
	_, e = s.Create(ctx, bad)
	require.Error(t, e)
	bad = in
	bad.Mode = "fake"
	_, e = s.Create(ctx, bad)
	require.Error(t, e)
	bad = in
	bad.IdempotencyKey = strings.ToUpper(key)
	_, e = s.Create(ctx, bad)
	require.Error(t, e)
	_, e = s.Create(context.Background(), in)
	require.Error(t, e)
	require.Equal(t, 1, r.creates)
	answer := types.CareerInterviewAnswerWrite{ExpectedRevision: 2, QuestionID: uuid.NewString(), QuestionSequence: 1, Text: " 原样回答 ", IdempotencyKey: key}
	out, e := s.Answer(ctx, uuid.NewString(), answer)
	require.NoError(t, e)
	require.Equal(t, "ended", out.Session.Status, "service must not preflight terminal state and block repository replay")
	require.Equal(t, answer.Text, r.answer.Text)
	require.Len(t, r.answer.RequestKey, 64)
	for _, text := range []string{" ", "bad\x00", "bad\u202e", "bad\u2066", strings.Repeat("中", types.CareerInterviewMaxAnswerRunes+1)} {
		bad := answer
		bad.Text = text
		_, e = s.Answer(ctx, uuid.NewString(), bad)
		require.Error(t, e)
	}
	badAnswer := answer
	badAnswer.Skipped = true
	_, e = s.Answer(ctx, uuid.NewString(), badAnswer)
	require.Error(t, e)
	badAnswer.Text = ""
	_, e = s.Answer(ctx, uuid.NewString(), badAnswer)
	require.NoError(t, e)
	for _, sequence := range []int{0, 2, 40, 41} {
		bad := answer
		bad.QuestionSequence = sequence
		_, e = s.Answer(ctx, uuid.NewString(), bad)
		require.Error(t, e)
	}
	_, e = s.End(ctx, uuid.NewString(), 0)
	require.Error(t, e)
	_, e = s.Cancel(ctx, "bad-id", 1)
	require.Error(t, e)
	require.Error(t, s.Delete(context.Background(), uuid.NewString(), 1))
	_, _, e = s.List(ctx, "tech", "active", 101, 0)
	require.Error(t, e)
	_, _, e = s.List(ctx, "tech", "imaginary", 20, 0)
	require.Error(t, e)
	require.Equal(t, 2, r.answers)
}
