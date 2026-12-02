package careerinterviewmodel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerinterview"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

type modelDouble struct {
	interfaces.ModelService
	model *types.Model
	gets  int
}

func (m *modelDouble) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	m.gets++
	return m.model, nil
}

type baseChat = chat.Chat

type chatDouble struct {
	baseChat
	calls int
	fn    func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error)
}

func (c *chatDouble) Chat(ctx context.Context, m []chat.Message, o *chat.ChatOptions) (*types.ChatResponse, error) {
	c.calls++
	return c.fn(ctx, m, o)
}
func fixture(t *testing.T) (context.Context, *careerinterview.Prepared, *modelDouble, *chatDouble, *Generator, Permit) {
	t.Helper()
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	p, err := careerinterview.Prepare(inputFixture())
	require.NoError(t, err)
	m := &modelDouble{model: &types.Model{ID: "configured", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "http://127.0.0.1/v1"}}}
	output := `{"text":"具体职责是什么？","source_references":[{"source_id":"resume","start":0,"end":2,"quote":"参与"}],"answer_references":[]}`
	c := &chatDouble{fn: func(ctx context.Context, msg []chat.Message, opts *chat.ChatOptions) (*types.ChatResponse, error) {
		require.True(t, api.IsPrivateModelCall(ctx))
		require.Len(t, msg, 2)
		system, schema, e := prompt(p.ModelInput().Mode, p.ModelInput().Operation)
		require.NoError(t, e)
		raw, e := payload(p)
		require.NoError(t, e)
		require.Equal(t, []chat.Message{{Role: "system", Content: system}, {Role: "user", Content: userPrefix + string(raw)}}, msg)
		require.Equal(t, schema, opts.Format)
		require.Empty(t, opts.Tools)
		require.Equal(t, api.CacheRetentionNone, opts.CacheRetention)
		return &types.ChatResponse{Content: output, FinishReason: "stop"}, nil
	}}
	g := New(m, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
	g.factory = func(*careermodelsnapshot.Snapshot, types.CareerScope, string) (chat.Chat, error) { return c, nil }
	scope, err := types.CareerScopeFromContext(ctx)
	require.NoError(t, err)
	pd, err := PayloadDigest(p)
	require.NoError(t, err)
	md, err := SnapshotDigest(m.model)
	require.NoError(t, err)
	protocol, err := PromptDigest(p.ModelInput().Mode, p.ModelInput().Operation)
	require.NoError(t, err)
	b := Binding{IntentID: uuid.NewString(), RunID: uuid.NewString(), SessionID: uuid.NewString(), SessionRevision: 1, ExpectedNextSequence: 1, Operation: types.CareerInterviewQuestionOperation, PayloadDigest: pd, ModelDigest: md, ProtocolDigest: protocol, LeaseToken: uuid.NewString(), DeadlineAt: time.Now().Add(time.Minute)}
	permit := TrustedPermit(scope, "configured", p, b, func(ctx context.Context, got Binding) error {
		require.Equal(t, b, got)
		require.True(t, api.IsPrivateModelCall(ctx))
		return nil
	})
	require.True(t, permit.valid)
	return ctx, p, m, c, g, permit
}
func TestGenerateSingleSendAndExactQuestion(t *testing.T) {
	ctx, p, m, c, g, permit := fixture(t)
	copy := permit
	out, err := g.Generate(ctx, "configured", p, permit)
	require.NoError(t, err)
	require.NotNil(t, out.Question)
	require.Nil(t, out.Review)
	_, err = g.Generate(ctx, "configured", p, copy)
	require.ErrorIs(t, err, Forbidden)
	require.Equal(t, 1, c.calls)
	require.GreaterOrEqual(t, m.gets, 1)
	encoded, err := json.Marshal(permit)
	require.NoError(t, err)
	require.JSONEq(t, "{}", string(encoded))
}
func TestFailClosedBoundaries(t *testing.T) {
	for _, kind := range []string{"disabled", "zero", "zero-prepared", "different-prepared", "scope", "expired", "model-change", "protocol", "payload", "fence", "cancelled", "missing-fence"} {
		t.Run(kind, func(t *testing.T) {
			ctx, p, m, c, g, permit := fixture(t)
			switch kind {
			case "disabled":
				g = New(m, Config{})
			case "zero":
				permit = Permit{}
			case "zero-prepared":
				p = &careerinterview.Prepared{}
			case "different-prepared":
				p, _ = careerinterview.Prepare(p.ModelInput())
			case "scope":
				ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "bob"})
			case "expired":
				permit.binding.DeadlineAt = time.Now().Add(-time.Second)
			case "model-change":
				m.model.Parameters.APIKey = "different-synthetic"
			case "protocol":
				permit.binding.ProtocolDigest = "wrong"
			case "payload":
				permit.binding.PayloadDigest = "wrong"
			case "fence":
				permit.fence = func(context.Context, Binding) error { return errors.New("private database detail") }
			case "cancelled":
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			case "missing-fence":
				permit.fence = nil
			}
			out, err := g.Generate(ctx, "configured", p, permit)
			require.Error(t, err)
			require.Nil(t, out)
			require.Zero(t, c.calls)
			require.NotContains(t, err.Error(), "private database")
		})
	}
}
func TestPermitRejectsMismatchedPersistentBindings(t *testing.T) {
	_, p, _, _, _, original := fixture(t)
	for _, mutate := range []func(*Binding){
		func(b *Binding) { b.IntentID = "" }, func(b *Binding) { b.RunID = "" }, func(b *Binding) { b.SessionID = "" }, func(b *Binding) { b.LeaseToken = "" },
		func(b *Binding) { b.SessionRevision++ }, func(b *Binding) { b.ExpectedNextSequence++ }, func(b *Binding) { b.Operation = "review" },
		func(b *Binding) { b.PayloadDigest = b.ModelDigest }, func(b *Binding) { b.ProtocolDigest = b.ModelDigest },
		func(b *Binding) { b.ModelDigest = "BAD" }, func(b *Binding) { b.DeadlineAt = time.Time{} },
	} {
		b := original.binding
		mutate(&b)
		invalid := TrustedPermit(original.scope, original.modelID, p, b, original.fence)
		require.False(t, invalid.valid)
	}
	require.False(t, TrustedPermit(original.scope, original.modelID, p, original.binding, nil).valid)
}
func TestOutputAndProviderErrorsDoNotRetryOrLeak(t *testing.T) {
	for _, kind := range []string{"provider", "malformed", "duplicate", "tool", "length", "nil"} {
		t.Run(kind, func(t *testing.T) {
			ctx, p, _, c, g, permit := fixture(t)
			c.fn = func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
				switch kind {
				case "provider":
					return nil, errors.New("PRIVATE_PROVIDER_RESPONSE")
				case "nil":
					return nil, nil
				case "tool":
					return &types.ChatResponse{FinishReason: "tool_calls"}, nil
				case "length":
					return &types.ChatResponse{FinishReason: "length"}, nil
				case "duplicate":
					return &types.ChatResponse{FinishReason: "stop", Content: `{"text":"a","text":"b","source_references":[],"answer_references":[]}`}, nil
				default:
					return &types.ChatResponse{FinishReason: "stop", Content: "PRIVATE_INVALID_OUTPUT"}, nil
				}
			}
			out, err := g.Generate(ctx, "configured", p, permit)
			require.Error(t, err)
			require.Nil(t, out)
			require.NotContains(t, err.Error(), "PRIVATE_")
			_, err = g.Generate(ctx, "configured", p, permit)
			require.Error(t, err)
			require.Equal(t, 1, c.calls)
		})
	}
}

func TestReviewAllSkippedIsExplicitlyInsufficient(t *testing.T) {
	ctx, _, _, c, g, old := fixture(t)
	input := inputFixture()
	input.Operation = types.CareerInterviewReviewOperation
	input.Transcript = []types.CareerInterviewMessage{{ID: "q1", Sequence: 1, Role: "assistant", Kind: "question", Text: "职责？"}, {ID: "a1", Sequence: 2, Role: "user", Kind: "skipped", Text: ""}}
	input.ExpectedNextSequence = 3
	p, err := careerinterview.Prepare(input)
	require.NoError(t, err)
	b := old.binding
	b.Operation = input.Operation
	b.ExpectedNextSequence = 3
	b.PayloadDigest, err = PayloadDigest(p)
	require.NoError(t, err)
	b.ProtocolDigest, err = PromptDigest(input.Mode, input.Operation)
	require.NoError(t, err)
	permit := TrustedPermit(old.scope, old.modelID, p, b, func(context.Context, Binding) error { return nil })
	review := types.CareerInterviewReviewOutput{RubricVersion: types.CareerInterviewRubricVersion, AssessmentKind: "model_subjective", Dimensions: []types.CareerInterviewDimension{}}
	for _, id := range []string{"relevance", "reasoning", "evidence_specificity", "communication"} {
		review.Dimensions = append(review.Dimensions, types.CareerInterviewDimension{ID: id, Status: "insufficient_evidence", Score: nil, Assessment: "没有回答证据", Evidence: []types.CareerInterviewAnswerReference{}, Improvement: "请先尝试回答"})
	}
	raw, err := json.Marshal(review)
	require.NoError(t, err)
	c.fn = func(ctx context.Context, m []chat.Message, o *chat.ChatOptions) (*types.ChatResponse, error) {
		expected, err := payload(p)
		require.NoError(t, err)
		require.Equal(t, userPrefix+string(expected), m[1].Content)
		require.JSONEq(t, reviewSchema, string(o.Format))
		return &types.ChatResponse{FinishReason: "stop", Content: string(raw)}, nil
	}
	out, err := g.Generate(ctx, "configured", p, permit)
	require.NoError(t, err)
	require.Nil(t, out.Question)
	require.Equal(t, review, *out.Review)
	require.Equal(t, 1, c.calls)
}

func TestValidatedRawResultIsCopiedAndRedacted(t *testing.T) {
	ctx, p, _, _, g, permit := fixture(t)
	out, err := g.Generate(ctx, "configured", p, permit)
	require.NoError(t, err)
	raw := out.CopyRawOutput()
	require.NotEmpty(t, raw)
	original := string(raw)
	raw[0] = '!'
	require.Equal(t, original, string(out.CopyRawOutput()))
	encoded, err := json.Marshal(out)
	require.NoError(t, err)
	require.Equal(t, "{}", string(encoded))
	require.Equal(t, "private interview result [redacted]", fmt.Sprintf("%+v", out))
	require.Equal(t, "private interview result [redacted]", fmt.Sprintf("%#v", *out))
	var zero *Result
	require.Nil(t, zero.CopyRawOutput())
}
