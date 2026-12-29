package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type careerExtractionRepository struct{ db *gorm.DB }

func NewCareerExtractionRepository(db *gorm.DB) interfaces.CareerExtractionRepository {
	return &careerExtractionRepository{db: db}
}
func (r *careerExtractionRepository) base(ctx context.Context) (*gorm.DB, error) {
	if ctx == nil || r.db == nil {
		return nil, errors.New("private extraction storage unavailable")
	}
	return r.db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx), nil
}
func (r *careerExtractionRepository) owned(ctx context.Context) (*gorm.DB, types.CareerScope, error) {
	scope, err := types.CareerScopeFromContext(ctx)
	if err != nil {
		return nil, scope, err
	}
	db, err := r.base(ctx)
	if err != nil {
		return nil, scope, err
	}
	// Admission precedes every private lookup, including missing-ID probes;
	// revoked callers receive the same denial for existing and random IDs.
	if _, err = careerActiveMembership(db, scope, false); err != nil {
		return nil, scope, err
	}
	return db, scope, nil
}
func extractionWorkerContext(ctx context.Context) error {
	if ctx == nil {
		return types.ErrCareerForbidden
	}
	for _, key := range []any{types.PrincipalContextKey, types.CallerContextKey, types.TenantIDContextKey, types.UserIDContextKey, types.TenantAPIKeyScopeContextKey} {
		if ctx.Value(key) != nil {
			return types.ErrCareerForbidden
		}
	}
	return nil
}
func extractionNow(now time.Time) time.Time {
	if now.IsZero() {
		now = time.Now()
	}
	return now.UTC().Truncate(time.Microsecond)
}
func extractionScope(run *types.CareerExtractionRun) types.CareerScope {
	return types.CareerScope{TenantID: run.TenantID, SubjectID: run.SubjectID}
}
func extractionFind(db *gorm.DB, scope types.CareerScope, id string, lock bool) (*types.CareerExtractionRun, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return nil, types.ErrCareerNotFound
	}
	id = parsed.String()
	var run types.CareerExtractionRun
	q := documentScope(db, scope).Where("id = ?", id)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.Take(&run).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, types.ErrCareerNotFound
		}
		return nil, err
	}
	if run.DocumentKind != types.CareerResume && run.DocumentKind != types.CareerJob {
		return nil, types.ErrCareerNotFound
	}
	if _, err := documentFind(db, scope, run.DocumentKind, run.DocumentID, false); err != nil {
		return nil, err
	}
	extractionUTC(&run)
	return &run, nil
}
func extractionUTC(run *types.CareerExtractionRun) {
	run.CreatedAt = run.CreatedAt.UTC()
	run.DeadlineAt = run.DeadlineAt.UTC()
	run.NextDispatchAt = run.NextDispatchAt.UTC()
	run.MembershipUpdatedAt = run.MembershipUpdatedAt.UTC()
	run.UserUpdatedAt = run.UserUpdatedAt.UTC()
	if run.StartedAt != nil {
		t := run.StartedAt.UTC()
		run.StartedAt = &t
	}
	if run.FinishedAt != nil {
		t := run.FinishedAt.UTC()
		run.FinishedAt = &t
	}
	if run.Events == nil {
		run.Events = []types.CareerExtractionEvent{}
	}
}

// Reuse the same strict admission policy as synchronous Career APIs; retain
// publication locks and the immutable run snapshot below.
type extractionMembership = careerMembershipSnapshot

func extractionMember(tx *gorm.DB, scope types.CareerScope) (*extractionMembership, error) {
	return careerActiveMembership(tx, scope, true)
}
func extractionMemberUnchanged(tx *gorm.DB, run *types.CareerExtractionRun) (bool, error) {
	member, err := extractionMember(tx, extractionScope(run))
	if errors.Is(err, types.ErrCareerForbidden) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return member.MembershipID == run.MembershipID && member.MembershipUpdatedAt.Equal(run.MembershipUpdatedAt) && member.UserUpdatedAt.Equal(run.UserUpdatedAt), nil
}
func extractionSource(tx *gorm.DB, scope types.CareerScope, kind, docID, versionID string) (*types.CareerDocumentVersion, error) {
	if kind != types.CareerResume && kind != types.CareerJob {
		return nil, types.ErrCareerNotFound
	}
	if _, err := documentFind(tx, scope, kind, docID, false); err != nil {
		return nil, err
	}
	var version types.CareerDocumentVersion
	if err := documentScope(tx, scope).Where("id = ? AND document_id = ?", versionID, docID).Take(&version).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, types.ErrCareerNotFound
		}
		return nil, err
	}
	if version.SourceKind != "file" || (version.MediaType != "application/pdf" && version.MediaType != "application/vnd.openxmlformats-officedocument.wordprocessingml.document") {
		return nil, types.ErrCareerNotFound
	}
	return &version, nil
}
func extractionSave(tx *gorm.DB, run *types.CareerExtractionRun) error {
	// Never use GORM Save here: its zero-row upsert fallback is inappropriate
	// for a leased state transition. Source/owner/parser/membership snapshots
	// are immutable; only lifecycle fields can change after admission.
	events, err := json.Marshal(run.Events)
	if err != nil {
		return err
	}
	result := documentScope(tx, extractionScope(run)).Model(&types.CareerExtractionRun{}).Where("id=?", run.ID).Updates(map[string]any{
		"status": run.Status, "started_at": run.StartedAt, "finished_at": run.FinishedAt,
		"deadline_at": run.DeadlineAt, "error_code": run.ErrorCode, "has_output": run.HasOutput,
		"events": string(events), "lease_token": run.LeaseToken, "next_dispatch_at": run.NextDispatchAt, "enqueue_attempts": run.EnqueueAttempts,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return types.ErrCareerNotFound
	}
	return nil
}
func extractionTerminal(tx *gorm.DB, run *types.CareerExtractionRun, state, code string, now time.Time) error {
	if types.CareerExtractionTerminal(run.Status) {
		return nil
	}
	run.Status = state
	run.FinishedAt = &now
	run.ErrorCode = code
	run.LeaseToken = ""
	run.HasOutput = state == types.CareerExtractionSucceeded
	var eventCode *string
	if code != "" {
		v := code
		eventCode = &v
	}
	run.Events = append(run.Events, types.CareerExtractionEvent{State: state, At: now, Code: eventCode})
	return extractionSave(tx, run)
}
func extractionExpire(tx *gorm.DB, run *types.CareerExtractionRun, now time.Time) error {
	if !types.CareerExtractionTerminal(run.Status) && !now.Before(run.DeadlineAt) {
		code := "execution_timeout"
		if run.Status == types.CareerExtractionQueued {
			code = "queue_timeout"
		}
		return extractionTerminal(tx, run, types.CareerExtractionTimedOut, code, now)
	}
	return nil
}
func validExtractionDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && value == strings.ToLower(value)
}

func (r *careerExtractionRepository) Create(ctx context.Context, input types.CareerExtractionCreate) (*types.CareerExtractionRun, error) {
	db, scope, err := r.owned(ctx)
	if err != nil {
		return nil, err
	}
	if (input.DocumentKind != types.CareerResume && input.DocumentKind != types.CareerJob) || !validExtractionDigest(input.RequestKey) || !validExtractionDigest(input.Fingerprint) || len(input.ParserVersion) == 0 || len(input.ParserVersion) > 160 {
		return nil, types.ErrCareerConflict
	}
	now := extractionNow(input.Now)
	var result *types.CareerExtractionRun
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := lockCareerSourceOwner(tx, scope); err != nil {
			return err
		}
		member, err := extractionMember(tx, scope)
		if err != nil {
			return err
		}
		var receipt types.CareerExtractionReceipt
		err = documentScope(tx, scope).Where("request_key=?", input.RequestKey).Take(&receipt).Error
		if err == nil {
			if receipt.RunID == nil {
				return types.ErrCareerNotFound
			}
			if receipt.Fingerprint != input.Fingerprint {
				return types.ErrCareerConflict
			}
			result, err = extractionFind(tx, scope, *receipt.RunID, false)
			if err == nil && result.DocumentKind != input.DocumentKind {
				return types.ErrCareerConflict
			}
			return err
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		version, err := extractionSource(tx, scope, input.DocumentKind, input.DocumentID, input.VersionID)
		if err != nil {
			return err
		}
		if err = access.RequireCareerSourceOwner(ctx, version.TenantID, version.SubjectID); err != nil {
			return err
		}
		// Expired attempts no longer consume active capacity, even after a restart.
		var expired []*types.CareerExtractionRun
		if err = documentScope(tx, scope).Where("status IN ? AND deadline_at<=?", []string{types.CareerExtractionQueued, types.CareerExtractionRunning}, now).Find(&expired).Error; err != nil {
			return err
		}
		for _, run := range expired {
			if err = extractionExpire(tx, run, now); err != nil {
				return err
			}
		}
		var total, active int64
		if err = documentScope(tx, scope).Model(&types.CareerExtractionRun{}).Count(&total).Error; err != nil {
			return err
		}
		if err = documentScope(tx, scope).Model(&types.CareerExtractionRun{}).Where("status IN ?", []string{types.CareerExtractionQueued, types.CareerExtractionRunning}).Count(&active).Error; err != nil {
			return err
		}
		if total >= types.CareerExtractionMaxOwnerRuns || active >= types.CareerExtractionMaxActive {
			return types.ErrCareerExtractionLimit
		}
		attempt := 1
		var parent *string
		if input.ParentRunID != "" {
			previous, err := extractionFind(tx, scope, input.ParentRunID, true)
			if err != nil {
				return err
			}
			if previous.DocumentKind != input.DocumentKind || previous.DocumentID != input.DocumentID || previous.VersionID != input.VersionID || previous.ParserVersion != input.ParserVersion {
				return types.ErrCareerConflict
			}
			if previous.Status != types.CareerExtractionFailed && previous.Status != types.CareerExtractionCancelled && previous.Status != types.CareerExtractionTimedOut {
				return types.ErrCareerConflict
			}
			if !extractionRetryable(previous.ErrorCode) {
				return types.ErrCareerConflict
			}
			if previous.Attempt >= types.CareerExtractionMaxAttempts {
				return types.ErrCareerConflict
			}
			var children int64
			if err = documentScope(tx, scope).Model(&types.CareerExtractionRun{}).Where("parent_run_id=?", previous.ID).Count(&children).Error; err != nil {
				return err
			}
			if children > 0 {
				return types.ErrCareerConflict
			}
			attempt = previous.Attempt + 1
			id := previous.ID
			parent = &id
		} else {
			var count int64
			if err = documentScope(tx, scope).Model(&types.CareerExtractionRun{}).Where("version_id=? AND parser_version=? AND parent_run_id IS NULL", input.VersionID, input.ParserVersion).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return types.ErrCareerConflict
			}
		}
		result = &types.CareerExtractionRun{DocumentKind: input.DocumentKind, ID: uuid.NewString(), TenantID: scope.TenantID, SubjectID: scope.SubjectID, DocumentID: input.DocumentID, VersionID: input.VersionID, SourceSHA256: version.SHA256, ParserVersion: input.ParserVersion, Status: types.CareerExtractionQueued, Attempt: attempt, ParentRunID: parent, CreatedAt: now, DeadlineAt: now.Add(types.CareerExtractionQueueTimeout), TimeoutSeconds: int(types.CareerExtractionTimeout / time.Second), Events: []types.CareerExtractionEvent{{State: types.CareerExtractionQueued, At: now}}, MembershipID: member.MembershipID, MembershipUpdatedAt: member.MembershipUpdatedAt, UserUpdatedAt: member.UserUpdatedAt, NextDispatchAt: now}
		if err = tx.Create(result).Error; err != nil {
			return err
		}
		receipt = types.CareerExtractionReceipt{TenantID: scope.TenantID, SubjectID: scope.SubjectID, RequestKey: input.RequestKey, Fingerprint: input.Fingerprint, RunID: &result.ID}
		return tx.Create(&receipt).Error
	})
	return result, err
}

func (r *careerExtractionRepository) Get(ctx context.Context, id string) (*types.CareerExtractionRun, error) {
	db, scope, err := r.owned(ctx)
	if err != nil {
		return nil, err
	}
	var result *types.CareerExtractionRun
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := lockCareerSourceOwner(tx, scope); err != nil {
			return err
		}
		result, err = extractionFind(tx, scope, id, true)
		if err != nil {
			return err
		}
		if err = access.RequireCareerSourceOwner(ctx, result.TenantID, result.SubjectID); err != nil {
			return err
		}
		if _, err = extractionMember(tx, scope); err != nil {
			return err
		}
		return extractionExpire(tx, result, extractionNow(time.Time{}))
	})
	return result, err
}
func (r *careerExtractionRepository) List(ctx context.Context, docID, versionID string, limit, offset int) ([]*types.CareerExtractionRun, int64, error) {
	return r.ListForKind(ctx, types.CareerResume, docID, versionID, limit, offset)
}
func (r *careerExtractionRepository) ListForKind(ctx context.Context, kind, docID, versionID string, limit, offset int) ([]*types.CareerExtractionRun, int64, error) {
	db, scope, err := r.owned(ctx)
	if err != nil {
		return nil, 0, err
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return nil, 0, types.ErrCareerConflict
	}
	rows := make([]*types.CareerExtractionRun, 0)
	var count int64
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := lockCareerSourceOwner(tx, scope); err != nil {
			return err
		}
		if _, err := extractionSource(tx, scope, kind, docID, versionID); err != nil {
			return err
		}
		if _, err := extractionMember(tx, scope); err != nil {
			return err
		}
		now := extractionNow(time.Time{})
		var expired []*types.CareerExtractionRun
		if err := documentScope(tx, scope).Where("document_id=? AND version_id=? AND status IN ? AND deadline_at<=?", docID, versionID, []string{types.CareerExtractionQueued, types.CareerExtractionRunning}, now).Find(&expired).Error; err != nil {
			return err
		}
		for _, run := range expired {
			if err := extractionExpire(tx, run, now); err != nil {
				return err
			}
		}
		if err := documentScope(tx, scope).Model(&types.CareerExtractionRun{}).Where("document_id=? AND version_id=?", docID, versionID).Count(&count).Error; err != nil {
			return err
		}
		if err := documentScope(tx, scope).Where("document_id=? AND version_id=?", docID, versionID).Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
			return err
		}
		for _, run := range rows {
			if err := access.RequireCareerSourceOwner(ctx, run.TenantID, run.SubjectID); err != nil {
				return err
			}
			extractionUTC(run)
		}
		return nil
	})
	return rows, count, err
}
func (r *careerExtractionRepository) Output(ctx context.Context, id string) (*types.CareerExtractionOutput, error) {
	db, scope, err := r.owned(ctx)
	if err != nil {
		return nil, err
	}
	var output types.CareerExtractionOutput
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := lockCareerSourceOwner(tx, scope); err != nil {
			return err
		}
		run, err := extractionFind(tx, scope, id, true)
		if err != nil {
			return err
		}
		if err = access.RequireCareerSourceOwner(ctx, run.TenantID, run.SubjectID); err != nil {
			return err
		}
		if _, err = extractionMember(tx, scope); err != nil {
			return err
		}
		if run.Status != types.CareerExtractionSucceeded || !run.HasOutput {
			return types.ErrCareerConflict
		}
		if err = documentScope(tx, scope).Where("run_id=?", id).Take(&output).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return types.ErrCareerNotFound
			}
			return err
		}
		return access.RequireCareerSourceOwner(ctx, output.TenantID, output.SubjectID)
	})
	if err != nil {
		return nil, err
	}
	if output.SourceBlocks == nil {
		output.SourceBlocks = []types.CareerExtractionBlock{}
	}
	if output.Metadata == nil {
		output.Metadata = map[string]string{}
	}
	return &output, nil
}
func (r *careerExtractionRepository) Cancel(ctx context.Context, id string, now time.Time) (*types.CareerExtractionRun, error) {
	db, scope, err := r.owned(ctx)
	if err != nil {
		return nil, err
	}
	now = extractionNow(now)
	var run *types.CareerExtractionRun
	expiredConflict := false
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := lockCareerSourceOwner(tx, scope); err != nil {
			return err
		}
		run, err = extractionFind(tx, scope, id, true)
		if err != nil {
			return err
		}
		if err = access.RequireCareerSourceOwner(ctx, run.TenantID, run.SubjectID); err != nil {
			return err
		}
		if _, err = extractionMember(tx, scope); err != nil {
			return err
		}
		if run.Status == types.CareerExtractionCancelled {
			return nil
		}
		if types.CareerExtractionTerminal(run.Status) {
			return types.ErrCareerConflict
		}
		if err = extractionExpire(tx, run, now); err != nil {
			return err
		}
		if types.CareerExtractionTerminal(run.Status) {
			expiredConflict = true
			return nil
		}
		return extractionTerminal(tx, run, types.CareerExtractionCancelled, "cancelled", now)
	})
	if err == nil && expiredConflict {
		return run, types.ErrCareerConflict
	}
	return run, err
}

// The preliminary row only selects an internal persisted owner. It is never
// returned until worker context, owner lock and the row itself are rechecked.
func (r *careerExtractionRepository) workerRun(ctx context.Context, id string, fn func(*gorm.DB, *types.CareerExtractionRun) error) error {
	if err := extractionWorkerContext(ctx); err != nil {
		return err
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return nil
	}
	id = parsed.String()
	db, err := r.base(ctx)
	if err != nil {
		return err
	}
	var seed types.CareerExtractionRun
	if err = db.Select("id", "tenant_id", "subject_id").Where("id=?", id).Take(&seed).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	scope := extractionScope(&seed)
	return db.Transaction(func(tx *gorm.DB) error {
		if err := lockCareerSourceOwner(tx, scope); err != nil {
			return err
		}
		run, err := extractionFind(tx, scope, id, true)
		if errors.Is(err, types.ErrCareerNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return fn(tx, run)
	})
}
func extractionLive(tx *gorm.DB, run *types.CareerExtractionRun) (*types.CareerDocumentVersion, string, error) {
	valid, err := extractionMemberUnchanged(tx, run)
	if err != nil {
		return nil, "", err
	}
	if !valid {
		return nil, "access_revoked", nil
	}
	version, err := extractionSource(tx, extractionScope(run), run.DocumentKind, run.DocumentID, run.VersionID)
	if errors.Is(err, types.ErrCareerNotFound) {
		return nil, "source_changed", nil
	}
	if err != nil {
		return nil, "", err
	}
	if version.SHA256 != run.SourceSHA256 {
		return nil, "source_changed", nil
	}
	return version, "", nil
}
func (r *careerExtractionRepository) Claim(ctx context.Context, id string, now time.Time) (*types.CareerExtractionLease, error) {
	now = extractionNow(now)
	var lease *types.CareerExtractionLease
	err := r.workerRun(ctx, id, func(tx *gorm.DB, run *types.CareerExtractionRun) error {
		if run.Status != types.CareerExtractionQueued {
			return nil
		}
		if err := extractionExpire(tx, run, now); err != nil {
			return err
		}
		if run.Status != types.CareerExtractionQueued {
			return nil
		}
		version, code, err := extractionLive(tx, run)
		if err != nil {
			return err
		}
		if code != "" {
			return extractionTerminal(tx, run, types.CareerExtractionFailed, code, now)
		}
		var blob types.CareerSourceBlob
		if err = documentScope(tx, extractionScope(run)).Where("version_id=? AND document_id=?", run.VersionID, run.DocumentID).Take(&blob).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return extractionTerminal(tx, run, types.CareerExtractionFailed, "source_changed", now)
			}
			return err
		}
		digest := sha256.Sum256(blob.Content)
		if hex.EncodeToString(digest[:]) != run.SourceSHA256 {
			return extractionTerminal(tx, run, types.CareerExtractionFailed, "source_changed", now)
		}
		run.Status = types.CareerExtractionRunning
		run.StartedAt = &now
		run.DeadlineAt = now.Add(types.CareerExtractionTimeout)
		run.LeaseToken = uuid.NewString()
		run.Events = append(run.Events, types.CareerExtractionEvent{State: types.CareerExtractionRunning, At: now})
		if err = extractionSave(tx, run); err != nil {
			return err
		}
		lease = &types.CareerExtractionLease{Run: run, Version: version, Content: blob.Content, Token: run.LeaseToken}
		return nil
	})
	return lease, err
}
func (r *careerExtractionRepository) CheckLease(ctx context.Context, id, token string, now time.Time) (bool, error) {
	now = extractionNow(now)
	valid := false
	err := r.workerRun(ctx, id, func(tx *gorm.DB, run *types.CareerExtractionRun) error {
		if run.Status != types.CareerExtractionRunning || token == "" || run.LeaseToken != token {
			return nil
		}
		if err := extractionExpire(tx, run, now); err != nil {
			return err
		}
		if run.Status != types.CareerExtractionRunning {
			return nil
		}
		_, code, err := extractionLive(tx, run)
		if err != nil {
			return err
		}
		if code != "" {
			return extractionTerminal(tx, run, types.CareerExtractionFailed, code, now)
		}
		valid = true
		return nil
	})
	return valid, err
}
func (r *careerExtractionRepository) Complete(ctx context.Context, id, token, state, code string, output *types.CareerExtractionOutput, now time.Time) (bool, error) {
	now = extractionNow(now)
	committed := false
	if state != types.CareerExtractionSucceeded && state != types.CareerExtractionFailed && state != types.CareerExtractionTimedOut && state != types.CareerExtractionCancelled {
		return false, types.ErrCareerConflict
	}
	err := r.workerRun(ctx, id, func(tx *gorm.DB, run *types.CareerExtractionRun) error {
		if run.Status != types.CareerExtractionRunning || token == "" || run.LeaseToken != token {
			return nil
		}
		if err := extractionExpire(tx, run, now); err != nil {
			return err
		}
		if run.Status != types.CareerExtractionRunning {
			return nil
		}
		_, invalid, err := extractionLive(tx, run)
		if err != nil {
			return err
		}
		if invalid != "" {
			return extractionTerminal(tx, run, types.CareerExtractionFailed, invalid, now)
		}
		if state == types.CareerExtractionSucceeded {
			if output == nil || len(output.Markdown) == 0 || len(output.Markdown) > 1<<20 || !utf8.ValidString(output.Markdown) || strings.ContainsRune(output.Markdown, '\x00') || len(output.SourceBlocks) > 10000 {
				state = types.CareerExtractionFailed
				code = "resource_limit"
			} else {
				normalized := *output
				if normalized.SourceBlocks == nil {
					normalized.SourceBlocks = []types.CareerExtractionBlock{}
				}
				if normalized.Metadata == nil {
					normalized.Metadata = map[string]string{}
				}
				encoded, e := json.Marshal(&normalized)
				if e != nil || len(encoded) > 4<<20 {
					state = types.CareerExtractionFailed
					code = "resource_limit"
				} else {
					var used int64
					if e = documentScope(tx, extractionScope(run)).Model(&types.CareerExtractionOutput{}).Select("COALESCE(SUM(byte_size),0)").Scan(&used).Error; e != nil {
						return e
					}
					if used > types.CareerExtractionMaxOutputBytes-int64(len(encoded)) {
						state = types.CareerExtractionFailed
						code = "resource_limit"
					} else {
						stored := normalized
						stored.RunID = run.ID
						stored.TenantID = run.TenantID
						stored.SubjectID = run.SubjectID
						stored.ByteSize = int64(len(encoded))
						if stored.SourceBlocks == nil {
							stored.SourceBlocks = []types.CareerExtractionBlock{}
						}
						if stored.Metadata == nil {
							stored.Metadata = map[string]string{}
						}
						if e = tx.Create(&stored).Error; e != nil {
							return e
						}
						code = ""
					}
				}
			}
		}
		// Only safe machine codes are persisted; arbitrary reader error strings never cross this boundary.
		if !extractionErrorCode(code) || (state != types.CareerExtractionSucceeded && code == "") {
			code = "parser_failure"
		}
		if err = extractionTerminal(tx, run, state, code, now); err != nil {
			return err
		}
		committed = true
		return nil
	})
	return committed, err
}
func extractionErrorCode(code string) bool {
	switch code {
	case "", "cancelled", "access_revoked", "source_changed", "queue_timeout", "execution_timeout", "lease_check_timeout", "resource_limit", "parser_failure", "parser_unavailable", "invalid_file", "needs_ocr", "ocr_unreadable", "empty_document":
		return true
	}
	return false
}
func (r *careerExtractionRepository) Reconcile(ctx context.Context, now time.Time, batch int) ([]*types.CareerExtractionRun, error) {
	if err := extractionWorkerContext(ctx); err != nil {
		return nil, err
	}
	if batch < 1 || batch > 500 {
		return nil, types.ErrCareerConflict
	}
	db, err := r.base(ctx)
	if err != nil {
		return nil, err
	}
	now = extractionNow(now)
	var candidates []types.CareerExtractionRun
	if err = db.Select("id").Where("status IN ? AND (deadline_at<=? OR (status=? AND next_dispatch_at<=?))", []string{types.CareerExtractionQueued, types.CareerExtractionRunning}, now, types.CareerExtractionQueued, now).Order("deadline_at ASC,id ASC").Limit(batch).Find(&candidates).Error; err != nil {
		return nil, err
	}
	ready := make([]*types.CareerExtractionRun, 0)
	for _, candidate := range candidates {
		if err = r.workerRun(ctx, candidate.ID, func(tx *gorm.DB, run *types.CareerExtractionRun) error {
			if err := extractionExpire(tx, run, now); err != nil {
				return err
			}
			if run.Status != types.CareerExtractionQueued || run.NextDispatchAt.After(now) {
				return nil
			}
			_, code, err := extractionLive(tx, run)
			if err != nil {
				return err
			}
			if code != "" {
				return extractionTerminal(tx, run, types.CareerExtractionFailed, code, now)
			}
			run.NextDispatchAt = now.Add(types.CareerExtractionDispatchInterval)
			run.EnqueueAttempts++
			if err = extractionSave(tx, run); err != nil {
				return err
			}
			ready = append(ready, run)
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return ready, nil
}

func extractionRetryable(code string) bool {
	switch code {
	case "parser_unavailable", "parser_failure", "queue_timeout", "execution_timeout", "lease_check_timeout", "cancelled":
		return true
	}
	return false
}
