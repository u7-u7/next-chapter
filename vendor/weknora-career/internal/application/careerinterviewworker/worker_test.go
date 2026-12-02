package careerinterviewworker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerinterview"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

type repoDouble struct {
	interfaces.CareerInterviewGenerationRepository
	lease                             *types.CareerInterviewGenerationLease
	claimed                           atomic.Bool
	consumes, continues, completes    atomic.Int32
	claimErr, consumeErr, completeErr error
	consumeOK, continueOK, completeOK bool
	completion                        types.CareerInterviewGenerationComplete
}

func (r *repoDouble) Claim(ctx context.Context, id string, now time.Time) (*types.CareerInterviewGenerationLease, error) {
	if !workerContext(ctx) {
		panic("private caller on worker repo")
	}
	if r.claimErr != nil {
		return nil, r.claimErr
	}
	if !r.claimed.CompareAndSwap(false, true) {
		return nil, nil
	}
	return r.lease, nil
}
func (r *repoDouble) ConsumeSend(ctx context.Context, b types.CareerInterviewSendBinding, now time.Time) (bool, error) {
	if !workerContext(ctx) || b != r.lease.Binding {
		panic("wrong private binding")
	}
	r.consumes.Add(1)
	return r.consumeOK, r.consumeErr
}
func (r *repoDouble) ContinueSend(ctx context.Context, b types.CareerInterviewSendBinding, now time.Time) (bool, error) {
	if !workerContext(ctx) || b != r.lease.Binding {
		panic("wrong private binding")
	}
	r.continues.Add(1)
	return r.continueOK, nil
}
func (r *repoDouble) Complete(ctx context.Context, in types.CareerInterviewGenerationComplete, now time.Time) (bool, error) {
	if !workerContext(ctx) || ctx.Err() != nil {
		panic("invalid bookkeeping context")
	}
	r.completes.Add(1)
	r.completion = in
	return r.completeOK && in.FailureCode == "", r.completeErr
}

type modelsDouble struct {
	interfaces.ModelService
	model *types.Model
}

func (m *modelsDouble) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	if !api.IsPrivateModelCall(ctx) {
		panic("missing private marker")
	}
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil || scope.TenantID != m.model.TenantID || scope.SubjectID != "web_user:alice" {
		panic("bad model owner")
	}
	return m.model, nil
}

type generatorFunc func(context.Context, string, *careerinterview.Prepared, careerinterviewmodel.Permit) (*careerinterviewmodel.Result, error)

func (f generatorFunc) Generate(ctx context.Context, id string, p *careerinterview.Prepared, permit careerinterviewmodel.Permit) (*careerinterviewmodel.Result, error) {
	return f(ctx, id, p, permit)
}
func fixture(t *testing.T) (*Worker, *repoDouble) {
	t.Helper()
	input := types.CareerInterviewInput{Operation: "question", Mode: "tech", SessionRevision: 1, ExpectedNextSequence: 1, RubricVersion: types.CareerInterviewRubricVersion, Sources: []types.CareerInterviewSource{{ID: "resume", Kind: "resume", Text: "参与Go项目"}, {ID: "job", Kind: "job", Text: "Go经验"}}, Transcript: []types.CareerInterviewMessage{}}
	p, e := careerinterview.Prepare(input)
	require.NoError(t, e)
	m := &modelsDouble{model: &types.Model{ID: "configured", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "http://127.0.0.1/v1"}}}
	pd, e := careerinterviewmodel.PayloadDigest(p)
	require.NoError(t, e)
	md, e := careerinterviewmodel.SnapshotDigest(m.model)
	require.NoError(t, e)
	protocol, e := careerinterviewmodel.PromptDigest(input.Mode, input.Operation)
	require.NoError(t, e)
	run := types.CareerInterviewRunRecord{ID: uuid.NewString(), TenantID: 11, SubjectID: "web_user:alice", IntentID: uuid.NewString(), SessionID: uuid.NewString(), SessionRevision: 1, ExpectedNextSequence: 1, Operation: "question", Status: "running", ModelID: "configured", ModelDigest: md, ProtocolDigest: protocol, PayloadDigest: pd, LeaseToken: uuid.NewString(), DeadlineAt: time.Now().Add(time.Minute)}
	repo := &repoDouble{lease: &types.CareerInterviewGenerationLease{Run: run, Input: input, Binding: bindingFromRun(run)}, consumeOK: true, continueOK: true, completeOK: true}
	w := New(repo, m, careerinterviewmodel.Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
	return w, repo
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func native(t *testing.T, output string) *atomic.Int32 {
	t.Helper()
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	old := api.HTTPClient
	t.Cleanup(func() { api.HTTPClient = old })
	calls := &atomic.Int32{}
	api.HTTPClient = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		require.True(t, api.IsPrivateModelCall(r.Context()))
		body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": output}, "finish_reason": "stop"}}})
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
	})}
	return calls
}

const successfulRaw = " {\n\"text\":\"职责是什么？\",\"source_references\":[{\"source_id\":\"resume\",\"start\":0,\"end\":2,\"quote\":\"参与\"}],\"answer_references\":[] } "

func TestWorkerNativeOneSendAndOriginalRawCompletion(t *testing.T) {
	w, r := fixture(t)
	calls := native(t, successfulRaw)
	require.NoError(t, w.Run(context.Background(), r.lease.Run.ID))
	require.Equal(t, int32(1), calls.Load())
	require.Equal(t, int32(1), r.consumes.Load())
	require.Equal(t, int32(1), r.completes.Load())
	require.Empty(t, r.completion.FailureCode)
	require.Equal(t, successfulRaw, string(r.completion.RawOutput))
	require.GreaterOrEqual(t, r.continues.Load(), int32(1))
	require.NoError(t, w.Run(context.Background(), r.lease.Run.ID))
	require.Equal(t, int32(1), calls.Load())
}
func TestConsumeUnknownAndDeniedNeverSend(t *testing.T) {
	for _, uncertain := range []bool{false, true} {
		t.Run(map[bool]string{false: "denied", true: "unknown"}[uncertain], func(t *testing.T) {
			w, r := fixture(t)
			calls := native(t, successfulRaw)
			r.consumeOK = false
			if uncertain {
				r.consumeErr = errors.New("private db details")
			}
			err := w.Run(context.Background(), r.lease.Run.ID)
			if uncertain {
				require.ErrorIs(t, err, ErrUncertain)
			} else {
				require.NoError(t, err)
			}
			require.Zero(t, calls.Load())
			require.Zero(t, r.completes.Load())
		})
	}
}
func TestImmediateFenceRevocationNeverSends(t *testing.T) {
	w, r := fixture(t)
	calls := native(t, successfulRaw)
	r.continueOK = false
	require.ErrorIs(t, w.Run(context.Background(), r.lease.Run.ID), ErrUncertain)
	require.Zero(t, calls.Load())
	require.Equal(t, "delivery_unknown", r.completion.FailureCode)
	require.Empty(t, r.completion.RawOutput)
}
func TestPreSendDigestChangeFailsWithoutConsuming(t *testing.T) {
	for _, kind := range []string{"payload", "model", "protocol"} {
		t.Run(kind, func(t *testing.T) {
			w, r := fixture(t)
			calls := native(t, successfulRaw)
			switch kind {
			case "payload":
				r.lease.Input.Sources[0].Text += "变更"
			case "model":
				w.models.(*modelsDouble).model.Parameters.APIKey = "changed-synthetic"
			case "protocol":
				r.lease.Run.ProtocolDigest = r.lease.Run.ModelDigest
				r.lease.Binding = bindingFromRun(r.lease.Run)
			}
			require.ErrorIs(t, w.Run(context.Background(), r.lease.Run.ID), ErrUncertain)
			require.Zero(t, calls.Load())
			require.Zero(t, r.consumes.Load())
			require.NotEmpty(t, r.completion.FailureCode)
		})
	}
}
func TestPollCancelsLostAuthorityAndNoCallerLeaks(t *testing.T) {
	w, r := fixture(t)
	r.continueOK = false
	w.poll = time.Millisecond
	w.generator = generatorFunc(func(ctx context.Context, _ string, _ *careerinterview.Prepared, _ careerinterviewmodel.Permit) (*careerinterviewmodel.Result, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	require.ErrorIs(t, w.Run(context.Background(), r.lease.Run.ID), ErrUncertain)
	require.GreaterOrEqual(t, r.continues.Load(), int32(1))
	require.Equal(t, "delivery_unknown", r.completion.FailureCode)
}
func TestWorkerRejectsCallerDisabledAndCompletionUnknown(t *testing.T) {
	w, r := fixture(t)
	caller := types.WithPrincipal(context.Background(), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	require.ErrorIs(t, w.Run(caller, r.lease.Run.ID), ErrContext)
	require.False(t, r.claimed.Load())
	w.config.Enabled = false
	require.ErrorIs(t, w.Run(context.Background(), r.lease.Run.ID), ErrUnavailable)
	require.False(t, r.claimed.Load())
	w.config.Enabled = true
	calls := native(t, successfulRaw)
	r.completeErr = errors.New("private write unknown")
	require.ErrorIs(t, w.Run(context.Background(), r.lease.Run.ID), ErrUncertain)
	require.Equal(t, int32(1), calls.Load())
	require.NoError(t, w.Run(context.Background(), r.lease.Run.ID))
	require.Equal(t, int32(1), calls.Load())
}
func TestWorkerPanicAfterConsumeIsPrivateUnknown(t *testing.T) {
	w, r := fixture(t)
	w.generator = generatorFunc(func(context.Context, string, *careerinterview.Prepared, careerinterviewmodel.Permit) (*careerinterviewmodel.Result, error) {
		panic("private provider payload")
	})
	require.ErrorIs(t, w.Run(context.Background(), r.lease.Run.ID), ErrUncertain)
	require.Equal(t, "delivery_unknown", r.completion.FailureCode)
	require.Empty(t, r.completion.RawOutput)
}

func TestSuccessfulOutputCompletionFalseIsUncertain(t *testing.T) {
	w, r := fixture(t)
	calls := native(t, successfulRaw)
	r.completeOK = false
	require.ErrorIs(t, w.Run(context.Background(), r.lease.Run.ID), ErrUncertain)
	require.Equal(t, int32(1), calls.Load())
}
func TestMalformedProviderResponseIsNotPassedToRepository(t *testing.T) {
	w, r := fixture(t)
	calls := native(t, "PRIVATE_INVALID_PROVIDER_OUTPUT")
	require.ErrorIs(t, w.Run(context.Background(), r.lease.Run.ID), ErrUncertain)
	require.Equal(t, int32(1), calls.Load())
	require.Empty(t, r.completion.RawOutput)
	require.Equal(t, "delivery_unknown", r.completion.FailureCode)
}
