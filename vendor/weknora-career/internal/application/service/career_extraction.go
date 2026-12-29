package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerparser"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
)

type careerExtractionService struct {
	repo        interfaces.CareerExtractionRepository
	queue       interfaces.TaskEnqueuer
	parser      interfaces.CareerExtractionParser
	configError bool
	workers     chan struct{}
	now         func() time.Time
}

func NewCareerExtractionService(repo interfaces.CareerExtractionRepository, queue interfaces.TaskEnqueuer) interfaces.CareerExtractionService {
	parser, err := careerparser.NewFromEnv()
	s := &careerExtractionService{repo: repo, queue: queue, now: func() time.Time { return time.Now().UTC() }, workers: make(chan struct{}, 2)}
	if err != nil {
		s.configError = true
	} else if parser != nil {
		s.parser = parser
	}
	return s
}

// Explicit trusted provider injection is for controlled deployments/tests, never a request field.
func NewCareerExtractionServiceWithParser(repo interfaces.CareerExtractionRepository, queue interfaces.TaskEnqueuer, parser interfaces.CareerExtractionParser) interfaces.CareerExtractionService {
	return &careerExtractionService{repo: repo, queue: queue, parser: parser, now: func() time.Time { return time.Now().UTC() }, workers: make(chan struct{}, 2)}
}
func (s *careerExtractionService) Capabilities(ctx context.Context) (*types.CareerExtractionCapabilities, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	result := &types.CareerExtractionCapabilities{TimeoutSeconds: 30, MaxAttempts: 5, MaxActiveRuns: types.CareerExtractionMaxActive}
	reason := "not_configured"
	if s.configError {
		reason = "invalid_configuration"
	} else if s.parser != nil {
		result.Configured = s.parser.Configured()
		result.ParserVersion = s.parser.Version()
		if result.Configured {
			check, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			if s.parser.CheckReady(check) == nil && s.queue != nil {
				result.Ready = true
				return result, nil
			}
			reason = "unavailable"
		}
	}
	result.Reason = &reason
	return result, nil
}
func (s *careerExtractionService) requireReady(ctx context.Context) error {
	if s.configError || s.parser == nil || !s.parser.Configured() || s.queue == nil {
		return apperrors.NewServiceUnavailableError("Private source extraction is unavailable").WithDetails(map[string]string{"reason": "parser_unavailable"})
	}
	check, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := s.parser.CheckReady(check); err != nil {
		return apperrors.NewServiceUnavailableError("Private source extraction is unavailable").WithDetails(map[string]string{"reason": "parser_unavailable"})
	}
	return nil
}
func (s *careerExtractionService) Start(ctx context.Context, documentID, versionID string, input types.CareerExtractionWrite) (*types.CareerExtractionRun, error) {
	return s.StartForKind(ctx, types.CareerResume, documentID, versionID, input)
}
func (s *careerExtractionService) StartForKind(ctx context.Context, kind, documentID, versionID string, input types.CareerExtractionWrite) (*types.CareerExtractionRun, error) {
	if !careerDocumentKind(kind) {
		return nil, types.ErrCareerNotFound
	}

	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	doc, err := careerDocumentID(documentID)
	if err != nil {
		return nil, err
	}
	version, err := careerDocumentID(versionID)
	if err != nil {
		return nil, err
	}
	key, err := careerRequestKey(input.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	if err = s.requireReady(ctx); err != nil {
		return nil, err
	}
	command := types.CareerExtractionCreate{DocumentKind: kind, DocumentID: doc, VersionID: version, RequestKey: key, ParserVersion: s.parser.Version(), Now: s.now()}
	command.Fingerprint = extractionFingerprint(command)
	run, err := s.repo.Create(ctx, command)
	if err != nil {
		return nil, err
	}
	// The committed row is the durable outbox. Enqueue failure does not erase it;
	// reconciliation retries until the queue deadline. Lite dispatch is never in tx.
	s.dispatch(run)
	decorateExtraction(run)
	return run, nil
}
func (s *careerExtractionService) Retry(ctx context.Context, id string, input types.CareerExtractionWrite) (*types.CareerExtractionRun, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	id, err := careerDocumentID(id)
	if err != nil {
		return nil, err
	}
	key, err := careerRequestKey(input.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	parent, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !careerDocumentKind(parent.DocumentKind) {
		return nil, types.ErrCareerConflict
	}
	if !extractionError(parent.ErrorCode).Retryable || (parent.Status != types.CareerExtractionFailed && parent.Status != types.CareerExtractionCancelled && parent.Status != types.CareerExtractionTimedOut) {
		return nil, types.ErrCareerConflict
	}
	if err = s.requireReady(ctx); err != nil {
		return nil, err
	}
	if parent.ParserVersion != s.parser.Version() {
		return nil, types.ErrCareerConflict
	}
	command := types.CareerExtractionCreate{DocumentKind: parent.DocumentKind, DocumentID: parent.DocumentID, VersionID: parent.VersionID, ParentRunID: parent.ID, RequestKey: key, ParserVersion: parent.ParserVersion, Now: s.now()}
	command.Fingerprint = extractionFingerprint(command)
	run, err := s.repo.Create(ctx, command)
	if err != nil {
		return nil, err
	}
	s.dispatch(run)
	decorateExtraction(run)
	return run, nil
}
func (s *careerExtractionService) Get(ctx context.Context, id string) (*types.CareerExtractionRun, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	id, err := careerDocumentID(id)
	if err != nil {
		return nil, err
	}
	run, err := s.repo.Get(ctx, id)
	if err == nil {
		decorateExtraction(run)
	}
	return run, err
}
func (s *careerExtractionService) List(ctx context.Context, doc, version string, limit, offset int) ([]*types.CareerExtractionRun, int64, error) {
	return s.ListForKind(ctx, types.CareerResume, doc, version, limit, offset)
}
func (s *careerExtractionService) ListForKind(ctx context.Context, kind, doc, version string, limit, offset int) ([]*types.CareerExtractionRun, int64, error) {
	if !careerDocumentKind(kind) {
		return nil, 0, types.ErrCareerNotFound
	}

	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, 0, err
	}
	doc, err := careerDocumentID(doc)
	if err != nil {
		return nil, 0, err
	}
	version, err = careerDocumentID(version)
	if err != nil {
		return nil, 0, err
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return nil, 0, careerValidation("pagination", "outside supported range")
	}
	runs, total, err := s.repo.ListForKind(ctx, kind, doc, version, limit, offset)
	for _, run := range runs {
		decorateExtraction(run)
	}
	return runs, total, err
}
func (s *careerExtractionService) Output(ctx context.Context, id string) (*types.CareerExtractionOutput, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	id, err := careerDocumentID(id)
	if err != nil {
		return nil, err
	}
	return s.repo.Output(ctx, id)
}
func (s *careerExtractionService) Cancel(ctx context.Context, id string) (*types.CareerExtractionRun, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	id, err := careerDocumentID(id)
	if err != nil {
		return nil, err
	}
	run, err := s.repo.Cancel(ctx, id, s.now())
	if err == nil {
		decorateExtraction(run)
	}
	return run, err
}
func (s *careerExtractionService) dispatch(run *types.CareerExtractionRun) {
	if run == nil || run.Status != types.CareerExtractionQueued || s.queue == nil {
		return
	}
	payload, _ := json.Marshal(struct {
		RunID string `json:"run_id"`
	}{run.ID})
	_, _ = s.queue.Enqueue(asynq.NewTask(types.TypeCareerExtraction, payload), asynq.TaskID("career-extraction-"+run.ID+"-"+strconv.Itoa(run.EnqueueAttempts)), asynq.Queue(types.QueueDefault), asynq.MaxRetry(0), asynq.Timeout(35*time.Second))
}
func (s *careerExtractionService) Reconcile(ctx context.Context) error {
	runs, err := s.repo.Reconcile(ctx, s.now(), 100)
	if err != nil {
		return errors.New("private extraction reconciliation unavailable")
	}
	for _, run := range runs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.dispatch(run)
	}
	return nil
}
func extractionFingerprint(input types.CareerExtractionCreate) string {
	operation := "extract"
	if input.DocumentKind == types.CareerJob {
		operation = "extract-job-v1"
	}
	data, _ := json.Marshal([]string{operation, input.DocumentID, input.VersionID, input.ParentRunID, input.ParserVersion})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func decorateExtraction(run *types.CareerExtractionRun) {
	if run == nil {
		return
	}
	run.Error = nil
	if run.ErrorCode != "" {
		run.Error = extractionError(run.ErrorCode)
	}
	if run.Events == nil {
		run.Events = []types.CareerExtractionEvent{}
	}
}
func extractionError(code string) *types.CareerExtractionError {
	if code == "lease_check_timeout" {
		return &types.CareerExtractionError{Code: code, Retryable: true, SafeMessage: "Source authorization check timed out"}
	}
	messages := map[string]string{"parser_unavailable": "Private parser is temporarily unavailable", "invalid_file": "Source file cannot be processed", "resource_limit": "Extraction resource limit exceeded", "needs_ocr": "Source requires OCR; no OCR model was invoked", "ocr_unreadable": "Local OCR could not read every scanned page", "empty_document": "Source has no extractable text", "parser_failure": "Native source extraction failed", "queue_timeout": "Extraction did not start before its queue deadline", "execution_timeout": "Extraction exceeded its execution deadline", "access_revoked": "Source authorization changed", "cancelled": "Extraction was cancelled", "source_changed": "Source version is no longer available"}
	message, ok := messages[code]
	if !ok {
		code = "parser_failure"
		message = messages[code]
	}
	retryable := code == "parser_unavailable" || code == "parser_failure" || code == "queue_timeout" || code == "execution_timeout" || code == "cancelled"
	return &types.CareerExtractionError{Code: code, Retryable: retryable, SafeMessage: message}
}

// Handle receives only an opaque run id. No queued payload can confer ownership.
// Errors crossing native task/logging middleware are fixed strings, never parser diagnostics.
func (s *careerExtractionService) Handle(ctx context.Context, task *asynq.Task) (result error) {
	defer func() {
		if recover() != nil {
			result = errors.New("private extraction worker interrupted")
		}
	}()
	// Lite's native executor launches goroutines without a global pool. Bound
	// source bytes/parsers per process before loading a 10MiB private blob. A
	// busy dispatch leaves the durable row queued for the next outbox cycle.
	select {
	case s.workers <- struct{}{}:
		defer func() { <-s.workers }()
	case <-ctx.Done():
		return errors.New("private extraction worker interrupted")
	default:
		return nil
	}
	if task == nil || len(task.Payload()) > 128 {
		return errors.New("invalid private extraction task")
	}
	var payload struct {
		RunID string `json:"run_id"`
	}
	decoder := json.NewDecoder(strings.NewReader(string(task.Payload())))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&payload) != nil || decoder.Decode(new(any)) != io.EOF {
		return errors.New("invalid private extraction task")
	}
	id, err := uuid.Parse(payload.RunID)
	if err != nil {
		return errors.New("invalid private extraction task")
	}
	lease, err := s.repo.Claim(ctx, id.String(), s.now())
	if err != nil {
		return errors.New("private extraction claim unavailable")
	}
	if lease == nil {
		return nil
	}
	deadline := lease.Run.DeadlineAt
	parseCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	stop := make(chan struct{})
	watchDone := make(chan struct{})
	// Read only after watchDone closes. A failed check still cancels parsing.
	leaseCheckTimedOut := false
	go func() {
		defer close(watchDone)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-parseCtx.Done():
				return
			case <-ticker.C:
				check, done := context.WithTimeout(context.Background(), 2*time.Second)
				valid, e := s.repo.CheckLease(check, lease.Run.ID, lease.Token, s.now())
				leaseCheckTimedOut = e != nil && (errors.Is(e, context.DeadlineExceeded) || errors.Is(check.Err(), context.DeadlineExceeded))
				done()
				if e != nil || !valid {
					cancel()
					return
				}
			}
		}
	}()
	var parsed *types.ReadResult
	sourceDigest := sha256.Sum256(lease.Content)
	if hex.EncodeToString(sourceDigest[:]) != lease.Run.SourceSHA256 {
		err = errCareerExtractionSourceChanged
	} else if s.parser == nil || !s.parser.Configured() || s.parser.Version() != lease.Run.ParserVersion {
		err = careerparser.ErrUnavailable
	} else {
		parsed, err = safeCareerParse(s.parser, parseCtx, lease.Content, strings.TrimPrefix(strings.ToLower(filepath.Ext(lease.Version.FileName)), "."))
	}
	close(stop)
	<-watchDone
	status, code := types.CareerExtractionSucceeded, ""
	var output *types.CareerExtractionOutput
	if err != nil {
		status = types.CareerExtractionFailed
		switch {
		case errors.Is(err, context.DeadlineExceeded) || !s.now().Before(deadline):
			status = types.CareerExtractionTimedOut
			code = "execution_timeout"
		case leaseCheckTimedOut && ctx.Err() == nil && errors.Is(err, context.Canceled):
			code = "lease_check_timeout"
		case errors.Is(err, context.Canceled):
			code = "parser_failure"
		case errors.Is(err, errCareerExtractionSourceChanged):
			code = "source_changed"
		case errors.Is(err, careerparser.ErrUnavailable):
			code = "parser_unavailable"
		case errors.Is(err, careerparser.ErrInvalidFile):
			code = "invalid_file"
		case errors.Is(err, careerparser.ErrResourceLimit):
			code = "resource_limit"
		case errors.Is(err, careerparser.ErrNeedsOCR):
			code = "needs_ocr"
		case errors.Is(err, careerparser.ErrOCRUnreadable):
			code = "ocr_unreadable"
		case errors.Is(err, careerparser.ErrEmptyDocument):
			code = "empty_document"
		default:
			code = "parser_failure"
		}
	} else if parsed == nil {
		status = types.CareerExtractionFailed
		code = "parser_failure"
	} else {
		output, code = buildCareerExtractionOutput(lease, parsed)
		if code != "" {
			status = types.CareerExtractionFailed
		}
	}
	// The task's context may be cancelled, but terminal persistence must still get
	// a bounded chance to commit. Repository rechecks lease/deletion/membership.
	commitCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	_, err = s.repo.Complete(commitCtx, lease.Run.ID, lease.Token, status, code, output, s.now())
	if err != nil {
		return errors.New("private extraction completion unavailable")
	}
	return nil
}

func safeCareerParse(parser interfaces.CareerExtractionParser, ctx context.Context, content []byte, fileType string) (output *types.ReadResult, err error) {
	defer func() {
		if recover() != nil {
			output = nil
			err = careerparser.ErrParserFailure
		}
	}()
	return parser.Parse(ctx, content, fileType)
}

var errCareerExtractionSourceChanged = errors.New("private source changed")

// Defend the persistence boundary independently from the native adapter. No
// arbitrary metadata, remote media references or parser-provided quotes survive.
func buildCareerExtractionOutput(lease *types.CareerExtractionLease, parsed *types.ReadResult) (*types.CareerExtractionOutput, string) {
	if len(parsed.MarkdownContent) > 1<<20 || len(parsed.SourceBlocks) > 10000 {
		return nil, "resource_limit"
	}
	if !utf8.ValidString(parsed.MarkdownContent) || strings.TrimSpace(parsed.MarkdownContent) == "" {
		return nil, "parser_failure"
	}
	output := &types.CareerExtractionOutput{Markdown: parsed.MarkdownContent, SourceBlocks: make([]types.CareerExtractionBlock, 0, len(parsed.SourceBlocks)), Metadata: map[string]string{}}
	for key, value := range parsed.Metadata {
		switch key {
		case "parser":
			if value == "native_docreader" {
				output.Metadata[key] = value
			}
		case "coverage":
			if value == "text_only" {
				output.Metadata[key] = value
			}
		case "images_omitted":
			if value == "true" {
				output.Metadata[key] = value
			}
		case "locator_granularity":
			if value == "unknown" || value == "block" || value == "page" {
				output.Metadata[key] = value
			}
		case "page_count":
			if n, e := strconv.Atoi(value); e == nil && n >= 1 && n <= 10000 {
				output.Metadata[key] = strconv.Itoa(n)
			}
		}
	}
	kind := strings.TrimPrefix(strings.ToLower(filepath.Ext(lease.Version.FileName)), ".")
	if parsed.Metadata["coverage"] == careerparser.LocalOCRCoverage {
		count, err := strconv.Atoi(parsed.Metadata["ocr_page_count"])
		pages, pageErr := strconv.Atoi(output.Metadata["page_count"])
		if kind != "pdf" || lease.Run.ParserVersion != careerparser.LocalOCRVersion ||
			err != nil || pageErr != nil || count < 1 || count > careerparser.MaxLocalOCRPages || count > pages {
			return nil, "parser_failure"
		}
		output.Metadata["coverage"] = careerparser.LocalOCRCoverage
		output.Metadata["ocr_page_count"] = strconv.Itoa(count)
	}
	n := utf8.RuneCountInString(output.Markdown)
	for _, b := range parsed.SourceBlocks {
		if b.Start < 0 || b.End <= b.Start || b.End > n || b.Locator.Type != kind || b.Locator.SourceHash != lease.Run.SourceSHA256 {
			return nil, "parser_failure"
		}
		loc := types.SourceLocator{Type: kind, SourceHash: b.Locator.SourceHash, Partial: b.Locator.Partial}
		if kind == "pdf" {
			if b.Locator.Page < 1 || b.Locator.Page > 10000 {
				return nil, "parser_failure"
			}
			loc.Page = b.Locator.Page
			if len(b.Locator.BBox) != 0 && len(b.Locator.BBox) != 4 {
				return nil, "parser_failure"
			}
			for _, v := range b.Locator.BBox {
				if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
					return nil, "parser_failure"
				}
			}
			if len(b.Locator.BBox) == 4 && (b.Locator.BBox[0] > b.Locator.BBox[2] || b.Locator.BBox[1] > b.Locator.BBox[3]) {
				return nil, "parser_failure"
			}
			loc.BBox = append([]float64(nil), b.Locator.BBox...)
		} else if kind == "docx" {
			if b.Locator.Block < 1 {
				return nil, "parser_failure"
			}
			loc.Block = b.Locator.Block
		} else {
			return nil, "parser_failure"
		}
		output.SourceBlocks = append(output.SourceBlocks, types.CareerExtractionBlock{Start: b.Start, End: b.End, Locator: loc})
	}
	data, e := json.Marshal(output)
	if e != nil || len(data) > 4<<20 {
		return nil, "resource_limit"
	}
	output.ByteSize = int64(len(data))
	return output, ""
}
