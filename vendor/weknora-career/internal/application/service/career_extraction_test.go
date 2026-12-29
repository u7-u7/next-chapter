package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerparser"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
)

type extractionRepoDouble struct {
	mu                                    sync.Mutex
	createCalls                           int
	command                               types.CareerExtractionCreate
	run                                   *types.CareerExtractionRun
	lease                                 *types.CareerExtractionLease
	claimError, errorComplete, errorCheck error
	completeStatus, completeCode          string
	output                                *types.CareerExtractionOutput
	checkCalls                            int
	next                                  []*types.CareerExtractionRun
}

func (r *extractionRepoDouble) Create(_ context.Context, c types.CareerExtractionCreate) (*types.CareerExtractionRun, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.createCalls++
	r.command = c
	return r.run, nil
}
func (r *extractionRepoDouble) Get(context.Context, string) (*types.CareerExtractionRun, error) {
	return r.run, nil
}
func (r *extractionRepoDouble) List(context.Context, string, string, int, int) ([]*types.CareerExtractionRun, int64, error) {
	return []*types.CareerExtractionRun{r.run}, 1, nil
}
func (r *extractionRepoDouble) ListForKind(ctx context.Context, kind, id, version string, l, o int) ([]*types.CareerExtractionRun, int64, error) {
	return r.List(ctx, id, version, l, o)
}
func (r *extractionRepoDouble) Output(context.Context, string) (*types.CareerExtractionOutput, error) {
	return r.output, nil
}
func (r *extractionRepoDouble) Cancel(context.Context, string, time.Time) (*types.CareerExtractionRun, error) {
	return r.run, nil
}
func (r *extractionRepoDouble) Claim(context.Context, string, time.Time) (*types.CareerExtractionLease, error) {
	return r.lease, r.claimError
}
func (r *extractionRepoDouble) Complete(_ context.Context, _, _, status, code string, out *types.CareerExtractionOutput, _ time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.completeStatus = status
	r.completeCode = code
	r.output = out
	return true, r.errorComplete
}
func (r *extractionRepoDouble) CheckLease(context.Context, string, string, time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checkCalls++
	return true, r.errorCheck
}
func (r *extractionRepoDouble) Reconcile(context.Context, time.Time, int) ([]*types.CareerExtractionRun, error) {
	return r.next, nil
}

type extractionQueueDouble struct {
	payload []byte
	calls   int
	err     error
	taskID  string
}

func (q *extractionQueueDouble) Enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	q.calls++
	q.payload = append([]byte(nil), task.Payload()...)
	for _, opt := range opts {
		if opt.Type() == asynq.TaskIDOpt {
			q.taskID = opt.Value().(string)
		}
	}
	return nil, q.err
}

type extractionParserDouble struct {
	configured bool
	healthErr  error
	parse      func(context.Context, []byte, string) (*types.ReadResult, error)
	calls      int
}

func (p *extractionParserDouble) Configured() bool                 { return p.configured }
func (p *extractionParserDouble) Version() string                  { return "career-private-docreader/v1" }
func (p *extractionParserDouble) CheckReady(context.Context) error { return p.healthErr }
func (p *extractionParserDouble) Parse(ctx context.Context, b []byte, k string) (*types.ReadResult, error) {
	p.calls++
	return p.parse(ctx, b, k)
}
func extractionLeaseFixture() *types.CareerExtractionLease {
	content := []byte("%PDF-1.7 synthetic private test")
	hash := sha256.Sum256(content)
	now := time.Now().UTC()
	run := &types.CareerExtractionRun{DocumentKind: types.CareerResume, ID: uuid.NewString(), DocumentID: uuid.NewString(), VersionID: uuid.NewString(), Status: types.CareerExtractionRunning, SourceSHA256: hex.EncodeToString(hash[:]), ParserVersion: "career-private-docreader/v1", DeadlineAt: now.Add(time.Minute)}
	return &types.CareerExtractionLease{Run: run, Token: uuid.NewString(), Content: content, Version: &types.CareerDocumentVersion{FileName: "synthetic.pdf"}}
}
func extractionTask(id string) *asynq.Task {
	payload, _ := json.Marshal(map[string]string{"run_id": id})
	return asynq.NewTask(types.TypeCareerExtraction, payload)
}
func TestCareerExtractionReadinessStartAndDurableDispatch(t *testing.T) {
	repo := &extractionRepoDouble{run: &types.CareerExtractionRun{DocumentKind: types.CareerResume, ID: uuid.NewString(), Status: types.CareerExtractionQueued}}
	queue := &extractionQueueDouble{err: errors.New("queue down PRIVATE")}
	parser := &extractionParserDouble{}
	svc := NewCareerExtractionServiceWithParser(repo, queue, parser)
	ctx := careerServiceContext()
	body := types.CareerExtractionWrite{IdempotencyKey: uuid.NewString()}
	caps, err := svc.Capabilities(ctx)
	require.NoError(t, err)
	require.False(t, caps.Ready)
	require.Equal(t, "not_configured", *caps.Reason)
	_, err = svc.Start(ctx, uuid.NewString(), uuid.NewString(), body)
	require.Error(t, err)
	require.Zero(t, repo.createCalls)
	parser.configured = true
	parser.healthErr = errors.New("PRIVATE endpoint/token")
	_, err = svc.Start(ctx, uuid.NewString(), uuid.NewString(), body)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "PRIVATE")
	require.Zero(t, repo.createCalls)
	parser.healthErr = nil
	run, err := svc.Start(ctx, uuid.NewString(), uuid.NewString(), body)
	require.NoError(t, err)
	require.Equal(t, repo.run.ID, run.ID)
	require.Equal(t, 1, queue.calls)
	require.Equal(t, 1, repo.createCalls)
	require.NotEqual(t, body.IdempotencyKey, repo.command.RequestKey)
	var payload map[string]string
	require.NoError(t, json.Unmarshal(queue.payload, &payload))
	require.Equal(t, map[string]string{"run_id": run.ID}, payload)
	require.NotContains(t, string(queue.payload), "web_user")
	firstTaskID := queue.taskID
	repo.run.EnqueueAttempts = 1
	repo.next = []*types.CareerExtractionRun{repo.run}
	require.NoError(t, svc.Reconcile(context.Background()))
	require.NotEqual(t, firstTaskID, queue.taskID)
	require.Equal(t, 2, queue.calls)
}
func TestCareerExtractionWorkerSafeErrorsTimeoutAndOutput(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code string
	}{{"unavailable", careerparser.ErrUnavailable, "parser_unavailable"}, {"malformed", careerparser.ErrInvalidFile, "invalid_file"}, {"ocr", careerparser.ErrNeedsOCR, "needs_ocr"}, {"unreadable scan", careerparser.ErrOCRUnreadable, "ocr_unreadable"}, {"empty", careerparser.ErrEmptyDocument, "empty_document"}, {"limit", careerparser.ErrResourceLimit, "resource_limit"}, {"raw", errors.New("PRIVATE RESUME token"), "parser_failure"}, {"shutdown", context.Canceled, "parser_failure"}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &extractionRepoDouble{lease: extractionLeaseFixture()}
			p := &extractionParserDouble{configured: true, parse: func(context.Context, []byte, string) (*types.ReadResult, error) { return nil, tc.err }}
			svc := NewCareerExtractionServiceWithParser(repo, nil, p)
			require.NoError(t, svc.Handle(context.Background(), extractionTask(repo.lease.Run.ID)))
			require.Equal(t, tc.code, repo.completeCode)
			require.Nil(t, repo.output)
		})
	}
	t.Run("panic", func(t *testing.T) {
		repo := &extractionRepoDouble{lease: extractionLeaseFixture()}
		p := &extractionParserDouble{configured: true, parse: func(context.Context, []byte, string) (*types.ReadResult, error) { panic("PRIVATE SOURCE") }}
		svc := NewCareerExtractionServiceWithParser(repo, nil, p)
		require.NoError(t, svc.Handle(context.Background(), extractionTask(repo.lease.Run.ID)))
		require.Equal(t, "parser_failure", repo.completeCode)
	})
	t.Run("deadline", func(t *testing.T) {
		repo := &extractionRepoDouble{lease: extractionLeaseFixture()}
		repo.lease.Run.DeadlineAt = time.Now().Add(10 * time.Millisecond)
		p := &extractionParserDouble{configured: true, parse: func(ctx context.Context, _ []byte, _ string) (*types.ReadResult, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}
		require.NoError(t, NewCareerExtractionServiceWithParser(repo, nil, p).Handle(context.Background(), extractionTask(repo.lease.Run.ID)))
		require.Equal(t, types.CareerExtractionTimedOut, repo.completeStatus)
		require.Equal(t, "execution_timeout", repo.completeCode)
	})
	t.Run("check transient", func(t *testing.T) {
		repo := &extractionRepoDouble{lease: extractionLeaseFixture(), errorCheck: errors.New("temporary DB failure")}
		p := &extractionParserDouble{configured: true, parse: func(ctx context.Context, _ []byte, _ string) (*types.ReadResult, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}
		require.NoError(t, NewCareerExtractionServiceWithParser(repo, nil, p).Handle(context.Background(), extractionTask(repo.lease.Run.ID)))
		require.Equal(t, "parser_failure", repo.completeCode)
		require.True(t, extractionError(repo.completeCode).Retryable)
	})
	t.Run("check timed out cancels without publishing output", func(t *testing.T) {
		repo := &extractionRepoDouble{lease: extractionLeaseFixture(), errorCheck: context.DeadlineExceeded}
		p := &extractionParserDouble{configured: true, parse: func(ctx context.Context, _ []byte, _ string) (*types.ReadResult, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}
		require.NoError(t, NewCareerExtractionServiceWithParser(repo, nil, p).Handle(context.Background(), extractionTask(repo.lease.Run.ID)))
		require.Equal(t, "lease_check_timeout", repo.completeCode)
		require.True(t, extractionError(repo.completeCode).Retryable)
		require.Nil(t, repo.output)
	})
	t.Run("output DTO", func(t *testing.T) {
		repo := &extractionRepoDouble{lease: extractionLeaseFixture()}
		p := &extractionParserDouble{configured: true, parse: func(context.Context, []byte, string) (*types.ReadResult, error) {
			return &types.ReadResult{MarkdownContent: "合成Resume", Metadata: map[string]string{"parser": "native_docreader", "SECRET": "private"}, SourceBlocks: []types.SourceBlock{{Start: 0, End: 2, Locator: types.SourceLocator{Type: "pdf", Page: 1, SourceHash: repo.lease.Run.SourceSHA256, Quote: "PRIVATE OMIT", Title: "PRIVATE OMIT"}}}}, nil
		}}
		require.NoError(t, NewCareerExtractionServiceWithParser(repo, nil, p).Handle(context.Background(), extractionTask(repo.lease.Run.ID)))
		require.Equal(t, types.CareerExtractionSucceeded, repo.completeStatus)
		require.NotContains(t, repo.output.Metadata, "SECRET")
		require.Empty(t, repo.output.SourceBlocks[0].Locator.Quote)
		encoded, err := json.Marshal(repo.output)
		require.NoError(t, err)
		require.Contains(t, string(encoded), `"start":0`)
		require.NotContains(t, string(encoded), `"Start"`)
	})
}
func TestCareerExtractionWorkerRejectsUnsafeTasksAndChangedSource(t *testing.T) {
	repo := &extractionRepoDouble{}
	svc := NewCareerExtractionServiceWithParser(repo, nil, nil)
	for _, payload := range []string{`{}`, `{"run_id":"bad"}`, `{"run_id":"` + uuid.NewString() + `","tenant_id":11}`, `{"run_id":"` + uuid.NewString() + `"} {}`, strings.Repeat("x", 129)} {
		require.Error(t, svc.Handle(context.Background(), asynq.NewTask(types.TypeCareerExtraction, []byte(payload))))
	}
	require.NoError(t, svc.Handle(context.Background(), extractionTask(uuid.NewString()))) // unknown/deleted/terminal no-op
	repo.claimError = errors.New("PRIVATE DB sourcevalue")
	err := svc.Handle(context.Background(), extractionTask(uuid.NewString()))
	require.Error(t, err)
	require.NotContains(t, err.Error(), "PRIVATE")
	repo.claimError = nil
	repo.lease = extractionLeaseFixture()
	repo.lease.Content = []byte("tampered")
	p := &extractionParserDouble{configured: true}
	svc = NewCareerExtractionServiceWithParser(repo, nil, p)
	require.NoError(t, svc.Handle(context.Background(), extractionTask(repo.lease.Run.ID)))
	require.Zero(t, p.calls)
	require.Equal(t, "source_changed", repo.completeCode)
}

func TestCareerExtractionOutputRetainsOnlyConservativePartial(t *testing.T) {
	lease := extractionLeaseFixture()
	parsed := &types.ReadResult{MarkdownContent: "合成Resume", SourceBlocks: []types.SourceBlock{{Start: 0, End: 2, Locator: types.SourceLocator{Type: "pdf", Page: 1, SourceHash: lease.Run.SourceSHA256, Partial: true, Mapping: "untrusted", Quote: "do not propagate"}}}}
	out, code := buildCareerExtractionOutput(lease, parsed)
	require.Empty(t, code)
	require.True(t, out.SourceBlocks[0].Locator.Partial)
	require.Empty(t, out.SourceBlocks[0].Locator.Mapping)
	require.Empty(t, out.SourceBlocks[0].Locator.Quote)
}
