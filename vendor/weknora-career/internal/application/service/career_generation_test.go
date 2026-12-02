package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
)

type generationRepoDouble struct {
	interfaces.CareerGenerationRepository
	lease            *types.CareerGenerationLease
	claims, consumes int
	consumed, deny   bool
	completeErr      error
	continueSend     func() (bool, error)
	completions      []types.CareerGenerationCompletion
	runs             []*types.CareerGenerationRun
}

func (r *generationRepoDouble) Claim(ctx context.Context, id string, now time.Time) (*types.CareerGenerationLease, error) {
	r.claims++
	requireWorker := generationWorkerContext(ctx)
	if !requireWorker {
		return nil, types.ErrCareerForbidden
	}
	if r.consumed {
		return nil, nil
	}
	return r.lease, nil
}
func (r *generationRepoDouble) ConsumeSend(ctx context.Context, id, token, model, payload string, now time.Time) (bool, error) {
	r.consumes++
	if r.deny || r.consumed {
		return false, nil
	}
	r.consumed = true
	return true, nil
}
func (r *generationRepoDouble) Complete(ctx context.Context, c types.CareerGenerationCompletion, now time.Time) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	r.completions = append(r.completions, c)
	return true, r.completeErr
}
func (r *generationRepoDouble) Reconcile(context.Context, time.Time, int) ([]*types.CareerGenerationRun, error) {
	return r.runs, nil
}

type generationModels struct {
	interfaces.ModelService
	model *types.Model
	err   error
	calls int
}

func (m *generationModels) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	m.calls++
	return m.model, m.err
}

type generationTransport func(*http.Request) (*http.Response, error)

func (f generationTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type generationQueue struct {
	tasks []*asynq.Task
	opts  [][]asynq.Option
}

func (q *generationQueue) Enqueue(t *asynq.Task, o ...asynq.Option) (*asynq.TaskInfo, error) {
	q.tasks = append(q.tasks, t)
	q.opts = append(q.opts, o)
	return &asynq.TaskInfo{}, nil
}
func generationFixture(t *testing.T) (*CareerGenerationWorker, *generationRepoDouble, *generationModels, *asynq.Task) {
	t.Helper()
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	mk := func(kind string) *types.CareerStructure {
		return &types.CareerStructure{ID: uuid.NewString(), Revision: 1, Basis: types.CareerStructureBasis{DocumentKind: kind, SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}}
	}
	resume, job := mk(types.CareerResume), mk(types.CareerJob)
	resume.Claims = []types.CareerStructureClaim{{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "experience", Field: "statement", Value: "PRIVATE_SYNTHETIC 甲公司2024，仅协助并非独立负责", Status: "confirmed", Origin: "manual"}}
	job.Claims = []types.CareerStructureClaim{{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "jd_requirement", Field: "statement", Value: "岗位要求 Go", Status: "confirmed", Origin: "manual"}}
	block := types.CareerCompositionBlock{ID: uuid.NewString(), GroupIDs: []string{resume.Claims[0].GroupID}, Confirmed: true, Movable: true}
	review := &types.CareerCompositionBoundaryReview{ResumeID: resume.ID, ResumeRevision: 1, ResumeBasis: resume.Basis, JobID: job.ID, JobRevision: 1, JobBasis: job.Basis, Blocks: []types.CareerCompositionBlock{block}}
	run := &types.CareerGenerationRun{ID: uuid.NewString(), TenantID: 11, SubjectID: "web_user:alice", ModelID: "synthetic", DeadlineAt: time.Now().Add(time.Minute), Status: types.CareerGenerationRunning}
	lease := &types.CareerGenerationLease{Run: run, Token: uuid.NewString(), Sources: &types.CareerMatchSources{Resume: resume, Job: job}, BoundaryReview: review}
	repo := &generationRepoDouble{lease: lease}
	model := &types.Model{ID: "synthetic", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "http://127.0.0.1/v1"}}
	models := &generationModels{model: model}
	p, e := generationPrepared(lease)
	require.NoError(t, e)
	run.PayloadDigest, e = generationDigest(p.ModelInput())
	require.NoError(t, e)
	run.ModelDigest, e = careercompositionmodel.SnapshotDigest(model)
	require.NoError(t, e)
	worker := NewCareerGenerationWorker(repo, models, nil, careercompositionmodel.Config{Enabled: true, AllowedModelIDs: []string{"synthetic"}})
	payload, _ := json.Marshal(struct {
		RunID string `json:"run_id"`
	}{run.ID})
	return worker, repo, models, asynq.NewTask(types.TypeCareerGeneration, payload)
}
func generationHTTP(t *testing.T, repo *generationRepoDouble, kind string) *int {
	t.Helper()
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	old := api.HTTPClient
	calls := 0
	api.HTTPClient = &http.Client{Transport: generationTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		require.True(t, api.IsPrivateModelCall(r.Context()))
		require.True(t, repo.consumed)
		body, e := io.ReadAll(r.Body)
		require.NoError(t, e)
		require.Contains(t, string(body), "并非独立负责")
		var decoded map[string]any
		require.NoError(t, json.Unmarshal(body, &decoded))
		require.Nil(t, decoded["tools"])
		if kind == "panic" {
			panic("PRIVATE_TRANSPORT_PANIC")
		}
		if kind == "network" {
			return nil, errors.New("PRIVATE_TRANSPORT_ERROR")
		}
		proposal, _ := json.Marshal(map[string]any{"group_order": []string{repo.lease.BoundaryReview.Blocks[0].ID}, "requirement_links": []any{}})
		if kind == "invalid" {
			proposal = []byte(`{"group_order":["invented"],"requirement_links":[]}`)
		}
		out, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": string(proposal)}, "finish_reason": "stop"}}})
		code := 200
		if kind == "provider" {
			code = 400
			out = []byte("PRIVATE_PROVIDER_BODY image unsupported")
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(out)), Header: http.Header{}, Request: r}, nil
	})}
	t.Cleanup(func() { api.HTTPClient = old })
	return &calls
}
func TestCareerGenerationWorkerNativeSuccessAndNoReplay(t *testing.T) {
	w, r, _, task := generationFixture(t)
	calls := generationHTTP(t, r, "success")
	var logs bytes.Buffer
	l := logger.GetLogger(context.Background()).Logger
	old := l.Out
	l.SetOutput(&logs)
	defer l.SetOutput(old)
	require.NoError(t, w.Handle(context.Background(), task))
	require.Equal(t, 1, *calls, "consumed=%v safe completions=%v", r.consumed, r.completions)
	require.Len(t, r.completions, 1)
	require.Equal(t, types.CareerGenerationSucceeded, r.completions[0].Status)
	require.NotEmpty(t, r.completions[0].ProposalJSON)
	require.NotContains(t, string(r.completions[0].ProposalJSON), "PRIVATE_SYNTHETIC")
	require.NotContains(t, logs.String(), "PRIVATE_SYNTHETIC")
	require.NoError(t, w.Handle(context.Background(), task))
	require.Equal(t, 1, *calls)
	require.Equal(t, 1, r.consumes)
}
func TestCareerGenerationWorkerFailsClosedBeforeSend(t *testing.T) {
	for _, kind := range []string{"disabled", "caller", "tenant", "unknown_field", "duplicate", "wrong_type", "payload", "model", "unconfirmed", "denied", "expired"} {
		t.Run(kind, func(t *testing.T) {
			w, r, m, task := generationFixture(t)
			calls := generationHTTP(t, r, "success")
			ctx := context.Background()
			switch kind {
			case "disabled":
				w.enabled = false
			case "caller":
				ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
			case "tenant":
				ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(0))
			case "unknown_field":
				task = asynq.NewTask(types.TypeCareerGeneration, []byte(`{"run_id":"`+r.lease.Run.ID+`","owner":"alice"}`))
			case "duplicate":
				task = asynq.NewTask(types.TypeCareerGeneration, []byte(`{"run_id":"`+r.lease.Run.ID+`","run_id":"`+r.lease.Run.ID+`"}`))
			case "wrong_type":
				task = asynq.NewTask("other", task.Payload())
			case "payload":
				r.lease.Run.PayloadDigest = "wrong"
			case "model":
				m.model.Name = "changed"
			case "unconfirmed":
				r.lease.BoundaryReview.Blocks[0].Confirmed = false
			case "denied":
				r.deny = true
			case "expired":
				r.lease.Run.DeadlineAt = time.Now().Add(-time.Second)
			}
			_ = w.Handle(ctx, task)
			require.Zero(t, *calls)
			require.False(t, r.consumed)
		})
	}
}
func TestCareerGenerationWorkerUnknownAndSafeErrors(t *testing.T) {
	for _, kind := range []string{"network", "provider", "panic", "invalid"} {
		t.Run(kind, func(t *testing.T) {
			w, r, _, task := generationFixture(t)
			calls := generationHTTP(t, r, kind)
			err := w.Handle(context.Background(), task)
			if err != nil {
				require.NotContains(t, err.Error(), "PRIVATE")
			}
			require.Equal(t, 1, *calls)
			require.Len(t, r.completions, 1)
			c := r.completions[0]
			if kind == "invalid" {
				require.Equal(t, "invalid_model_output", c.SafeCode)
			} else {
				require.Equal(t, types.CareerGenerationUnknown, c.Status)
				require.Equal(t, "delivery_unknown", c.SafeCode)
			}
			require.Empty(t, c.ProposalJSON)
			require.NoError(t, w.Handle(context.Background(), task))
			require.Equal(t, 1, *calls)
		})
	}
}
func TestCareerGenerationReconcileOnlyUnconsumedIDTasks(t *testing.T) {
	w, r, _, _ := generationFixture(t)
	q := &generationQueue{}
	w.queue = q
	now := time.Now()
	r.runs = []*types.CareerGenerationRun{{ID: uuid.NewString(), Status: types.CareerGenerationQueued}, {ID: uuid.NewString(), Status: types.CareerGenerationQueued, SendConsumedAt: &now}, {ID: uuid.NewString(), Status: types.CareerGenerationQueued, DeliveryMayHaveOccurred: true}, {ID: uuid.NewString(), Status: types.CareerGenerationRunning}}
	require.NoError(t, w.Reconcile(context.Background()))
	require.Len(t, q.tasks, 1)
	require.Equal(t, types.TypeCareerGeneration, q.tasks[0].Type())
	require.JSONEq(t, `{"run_id":"`+r.runs[0].ID+`"}`, string(q.tasks[0].Payload()))
	found := false
	for _, o := range q.opts[0] {
		if strings.Contains(o.String(), "MaxRetry(0)") {
			found = true
		}
	}
	require.True(t, found)
}

func TestCareerGenerationCompletionFailureNeverResends(t *testing.T) {
	w, r, _, task := generationFixture(t)
	calls := generationHTTP(t, r, "success")
	r.completeErr = errors.New("PRIVATE_DATABASE_ERROR")
	err := w.Handle(context.Background(), task)
	require.EqualError(t, err, "private generation completion unavailable")
	require.Equal(t, 1, *calls)
	require.NoError(t, w.Handle(context.Background(), task))
	require.Equal(t, 1, *calls)
}

func TestCareerGenerationTaskCancellationHasUnknownDelivery(t *testing.T) {
	w, r, _, task := generationFixture(t)
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	old := api.HTTPClient
	defer func() { api.HTTPClient = old }()
	calls := 0
	api.HTTPClient = &http.Client{Transport: generationTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		cancel()
		<-req.Context().Done()
		return nil, req.Context().Err()
	})}
	require.NoError(t, w.Handle(ctx, task))
	require.Equal(t, 1, calls)
	require.Len(t, r.completions, 1)
	require.Equal(t, types.CareerGenerationUnknown, r.completions[0].Status)
	require.Equal(t, "delivery_unknown", r.completions[0].SafeCode)
}

func (r *generationRepoDouble) ContinueSend(context.Context, string, string, time.Time) (bool, error) {
	if r.continueSend != nil {
		return r.continueSend()
	}
	return true, nil
}
