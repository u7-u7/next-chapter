package repository

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/infrastructure/careercompose"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type careerGenerationRepository struct{ db *gorm.DB }

func NewCareerGenerationRepository(db *gorm.DB) interfaces.CareerGenerationRepository {
	return &careerGenerationRepository{db}
}
func generationScope(r *types.CareerGenerationRun) types.CareerScope {
	return types.CareerScope{TenantID: r.TenantID, SubjectID: r.SubjectID}
}
func generationPublic(r *types.CareerGenerationRun) {
	r.DeliveryMayHaveOccurred = r.SendConsumedAt != nil
	r.CreatedAt = r.CreatedAt.UTC()
	r.ConsentedAt = r.ConsentedAt.UTC()
	r.DeadlineAt = r.DeadlineAt.UTC()
	r.NextDispatchAt = r.NextDispatchAt.UTC()
	for _, ptr := range []**time.Time{&r.StartedAt, &r.FinishedAt, &r.SendConsumedAt} {
		if *ptr != nil {
			v := (*ptr).UTC()
			*ptr = &v
		}
	}
}
func generationFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerGenerationRun, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var r types.CareerGenerationRun
	if err := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&r).Error; err != nil {
		return nil, structureNotFound(err)
	}
	generationPublic(&r)
	return &r, nil
}
func (r *careerGenerationRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	return (&careerCompositionRepository{r.db}).transaction(ctx, fn)
}
func generationPrepared(s *types.CareerMatchSources, b *types.CareerCompositionBoundaryReview) (*careercompose.Prepared, error) {
	if b == nil {
		return nil, types.ErrCareerGenerationInvalid
	}
	blocks := make([]careercompose.ConfirmedBlock, 0, len(b.Blocks))
	for _, v := range b.Blocks {
		blocks = append(blocks, careercompose.ConfirmedBlock{ID: v.ID, GroupIDs: v.GroupIDs, Confirmed: v.Confirmed, Movable: v.Movable})
	}
	p, e := careercompose.PrepareWithBlocks(s.Resume, s.Job, careercompose.BoundaryReview{ResumeID: b.ResumeID, ResumeRevision: b.ResumeRevision, ResumeBasis: b.ResumeBasis, JobID: b.JobID, JobRevision: b.JobRevision, JobBasis: b.JobBasis, Blocks: blocks})
	if e != nil {
		return nil, types.ErrCareerGenerationInvalid
	}
	return p, nil
}
func generationPayload(p *careercompose.Prepared) string {
	b, _ := json.Marshal(p.ModelInput())
	return structureDigest(string(b))
}
func generationSource(tx *gorm.DB, run *types.CareerGenerationRun, current bool) (*types.CareerMatchSources, *types.CareerCompositionBoundaryReview, *careercompose.Prepared, error) {
	m, e := generationMaterialSource(tx, run, current, map[string]bool{})
	if e != nil {
		return nil, nil, nil, e
	}
	return m.sources, m.boundary, m.ordering, nil
}
func generationSave(tx *gorm.DB, r *types.CareerGenerationRun) error {
	return documentScope(tx, generationScope(r)).Model(&types.CareerGenerationRun{}).Where("id=?", r.ID).Updates(map[string]any{"status": r.Status, "started_at": r.StartedAt, "finished_at": r.FinishedAt, "deadline_at": r.DeadlineAt, "send_consumed_at": r.SendConsumedAt, "error_code": r.ErrorCode, "has_proposal": r.HasProposal, "lease_token": r.LeaseToken, "next_dispatch_at": r.NextDispatchAt, "dispatches": r.Dispatches}).Error
}
func generationTerminal(tx *gorm.DB, r *types.CareerGenerationRun, state, code string, now time.Time) error {
	r.Status = state
	r.ErrorCode = code
	r.FinishedAt = &now
	r.LeaseToken = ""
	generationPublic(r)
	return generationSave(tx, r)
}
func generationExpire(tx *gorm.DB, r *types.CareerGenerationRun, now time.Time) error {
	if types.CareerGenerationTerminal(r.Status) {
		return nil
	}
	live, err := generationSlotLive(tx, r)
	if err != nil {
		return err
	}
	if !live {
		if r.SendConsumedAt != nil {
			return generationTerminal(tx, r, types.CareerGenerationUnknown, "delivery_unknown", now)
		}
		return generationTerminal(tx, r, types.CareerGenerationFailed, "configuration_changed", now)
	}
	if r.DeadlineAt.After(now) {
		return nil
	}
	if r.SendConsumedAt != nil {
		return generationTerminal(tx, r, types.CareerGenerationUnknown, "delivery_unknown", now)
	}
	// A lost pre-send lease is safe to redispatch, but only within original queue budget.
	if r.Status == types.CareerGenerationRunning && r.CreatedAt.Add(types.CareerGenerationQueueTimeout).After(now) && r.Dispatches < 20 {
		r.Status = types.CareerGenerationQueued
		r.LeaseToken = ""
		r.DeadlineAt = r.CreatedAt.Add(types.CareerGenerationQueueTimeout)
		r.NextDispatchAt = now
		return generationSave(tx, r)
	}
	return generationTerminal(tx, r, types.CareerGenerationTimedOut, "queue_timeout", now)
}
func generationLive(tx *gorm.DB, r *types.CareerGenerationRun) (*types.CareerMatchSources, *types.CareerCompositionBoundaryReview, *careercompose.Prepared, string, error) {
	live, err := generationSlotLive(tx, r)
	if err != nil {
		return nil, nil, nil, "", err
	}
	if !live {
		return nil, nil, nil, "configuration_changed", nil
	}
	m, e := extractionMember(tx, generationScope(r))
	if errors.Is(e, types.ErrCareerForbidden) {
		return nil, nil, nil, "access_revoked", nil
	}
	if e != nil {
		return nil, nil, nil, "", e
	}
	if m.MembershipID != r.MembershipID || !m.MembershipUpdatedAt.Equal(r.MembershipUpdatedAt) || !m.UserUpdatedAt.Equal(r.UserUpdatedAt) {
		return nil, nil, nil, "access_revoked", nil
	}
	if r.Status == "running" && r.SendConsumedAt != nil {
		allowed, e := careerContinueModelRequest(tx, generationScope(r), "composition", r.ID)
		if e != nil {
			return nil, nil, nil, "", e
		}
		if !allowed {
			return nil, nil, nil, "configuration_changed", nil
		}
	}
	// Source helpers retain defense-in-depth principal checks. Derive this
	// internal execution context only from the locked persistent run, after live
	// membership snapshot validation; queue/request fields never choose an owner.
	userID := strings.TrimPrefix(r.SubjectID, "web_user:")
	if userID == "" || userID == r.SubjectID {
		return nil, nil, nil, "access_revoked", nil
	}
	ownerCtx := types.WithPrincipal(context.WithValue(tx.Statement.Context, types.TenantIDContextKey, r.TenantID), types.Principal{Type: types.PrincipalWebUser, ID: userID, ActingVia: "career-generation:" + r.ID})
	s, b, p, e := generationSource(tx.WithContext(ownerCtx), r, true)
	if errors.Is(e, types.ErrCareerConflict) || errors.Is(e, types.ErrCareerNotFound) || errors.Is(e, types.ErrCareerCompositionInvalid) || errors.Is(e, types.ErrCareerGenerationInvalid) {
		return nil, nil, nil, "source_changed", nil
	}
	return s, b, p, "", e
}
func (r *careerGenerationRepository) Create(ctx context.Context, in types.CareerGenerationCreate) (out *types.CareerGenerationRun, err error) {
	if !generationRewriteOptions(in.Operation, in.RewriteTargetIDs, in.BaseApprovedID, in.ProtocolDigest, in.Operation == types.CareerGenerationRewrite, in.IncludeRewriteReason) || !structureID(in.CompositionID) || in.BoundaryRevision < 2 || in.BoundaryRevision > 50 || len(in.ModelID) == 0 || len(in.ModelID) > 256 || !utf8.ValidString(in.ModelID) || strings.ContainsRune(in.ModelID, 0) || !validExtractionDigest(in.ModelDigest) || !validExtractionDigest(in.PayloadDigest) || !validExtractionDigest(in.ConsentDigest) || !validExtractionDigest(in.RequestKey) {
		return nil, types.ErrCareerGenerationInvalid
	}
	now := extractionNow(in.Now)
	fingerprintInput := in
	fingerprintInput.Now = time.Time{}
	raw, _ := json.Marshal(fingerprintInput)
	fingerprint := structureDigest(string(raw))
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		m, e := extractionMember(tx, s)
		if e != nil {
			return e
		}
		var receipt types.CareerGenerationReceipt
		e = documentScope(tx, s).Where("request_key=?", in.RequestKey).Take(&receipt).Error
		if e == nil {
			if receipt.RunID == nil {
				return types.ErrCareerNotFound
			}
			if receipt.Fingerprint != fingerprint {
				return types.ErrCareerConflict
			}
			out, e = generationFind(tx, s, *receipt.RunID)
			return e
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		seed := &types.CareerGenerationRun{TenantID: s.TenantID, SubjectID: s.SubjectID, CompositionID: in.CompositionID, BoundaryRevision: in.BoundaryRevision, PayloadDigest: in.PayloadDigest, Operation: in.Operation, RewriteTargetIDs: in.RewriteTargetIDs, BaseApprovedID: in.BaseApprovedID, ProtocolDigest: in.ProtocolDigest, IncludeRewriteReason: in.IncludeRewriteReason}
		if _, _, _, e = generationSource(tx, seed, true); e != nil {
			return e
		}
		var expired []*types.CareerGenerationRun
		if e = documentScope(tx, s).Where("status IN ? AND deadline_at<=?", []string{"queued", "running"}, now).Find(&expired).Error; e != nil {
			return e
		}
		for _, v := range expired {
			if e = generationExpire(tx, v, now); e != nil {
				return e
			}
		}
		slot, e := generationSlotGuard(tx, s, in, now)
		if e != nil {
			return e
		}
		var total, active, consents int64
		if e = documentScope(tx, s).Model(&types.CareerGenerationRun{}).Count(&total).Error; e != nil {
			return e
		}
		if e = documentScope(tx, s).Model(&types.CareerGenerationRun{}).Where("status IN ?", []string{"queued", "running"}).Count(&active).Error; e != nil {
			return e
		}
		if total >= types.CareerGenerationMaxOwnerRuns || active >= types.CareerGenerationMaxActive {
			return types.ErrCareerGenerationLimit
		}
		if e = documentScope(tx, s).Model(&types.CareerGenerationReceipt{}).Where("consent_digest=?", in.ConsentDigest).Count(&consents).Error; e != nil {
			return e
		}
		if consents != 0 {
			return types.ErrCareerConflict
		}
		attempt := 1
		var parent *string
		if in.ParentRunID != "" {
			previous, e := generationFind(tx, s, in.ParentRunID)
			if e != nil {
				return e
			}
			if !types.CareerGenerationTerminal(previous.Status) || (in.Operation == "" && previous.Status == types.CareerGenerationSucceeded && previous.BoundaryRevision == in.BoundaryRevision) || previous.CompositionID != in.CompositionID || previous.Operation != in.Operation || previous.Attempt >= types.CareerGenerationMaxAttempts {
				return types.ErrCareerConflict
			}
			var children int64
			if e = documentScope(tx, s).Model(&types.CareerGenerationRun{}).Where("parent_run_id=?", previous.ID).Count(&children).Error; e != nil {
				return e
			}
			if children > 0 {
				return types.ErrCareerConflict
			}
			attempt = previous.Attempt + 1
			parent = &previous.ID
		}
		out = &types.CareerGenerationRun{Operation: in.Operation, RewriteTargetIDs: append([]string(nil), in.RewriteTargetIDs...), BaseApprovedID: in.BaseApprovedID, ProtocolDigest: in.ProtocolDigest, IncludeRewriteReason: in.IncludeRewriteReason, ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, CompositionID: in.CompositionID, BoundaryRevision: in.BoundaryRevision, ModelID: in.ModelID, ModelDigest: in.ModelDigest, PayloadDigest: in.PayloadDigest, ConsentDigest: in.ConsentDigest, Status: types.CareerGenerationQueued, Attempt: attempt, ParentRunID: parent, CreatedAt: now, ConsentedAt: now, DeadlineAt: now.Add(types.CareerGenerationQueueTimeout), MembershipID: m.MembershipID, MembershipUpdatedAt: m.MembershipUpdatedAt, UserUpdatedAt: m.UserUpdatedAt, NextDispatchAt: now}
		if e = tx.Create(out).Error; e != nil {
			return e
		}
		if e = generationSlotAdvance(tx, s, slot, out.ID); e != nil {
			return e
		}
		return tx.Create(&types.CareerGenerationReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, Fingerprint: fingerprint, ConsentDigest: in.ConsentDigest, RunID: &out.ID}).Error
	})
	return
}
func (r *careerGenerationRepository) Get(ctx context.Context, id string) (out *types.CareerGenerationRun, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var e error
		out, e = generationFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, _, _, e = generationSource(tx, out, false); e != nil {
			return e
		}
		return generationExpire(tx, out, extractionNow(time.Time{}))
	})
	return
}
func (r *careerGenerationRepository) List(ctx context.Context, id string, limit, offset int, expected ...string) (out []*types.CareerGenerationRun, total int64, err error) {
	out = []*types.CareerGenerationRun{}
	op, e := generationExpectedOperation(expected, true)
	if e != nil {
		return nil, 0, e
	}
	if err = compositionPage(limit, offset); err != nil {
		return
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if _, e := compositionFind(tx, s, id); e != nil {
			return e
		}
		q := func() *gorm.DB {
			q := documentScope(tx, s).Model(&types.CareerGenerationRun{}).Where("composition_id=?", id)
			if op != "all" {
				q = q.Where("operation=?", op)
			}
			return q
		}
		if e := q().Count(&total).Error; e != nil {
			return e
		}
		if e := q().Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&out).Error; e != nil {
			return e
		}
		for _, v := range out {
			if _, _, _, e := generationSource(tx, v, false); e != nil {
				return e
			}
			// History is a persisted snapshot, not lease maintenance. Opening
			// this page must never requeue a lost lease or classify delivery.
			generationPublic(v)
		}
		return nil
	})
	return
}
func (r *careerGenerationRepository) Proposal(ctx context.Context, id string) (out *types.CareerGenerationProposal, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		run, e := generationFind(tx, s, id)
		if e != nil {
			return e
		}
		material, e := generationMaterialSource(tx, run, false, map[string]bool{})
		if e != nil {
			return e
		}
		if run.Status != "succeeded" || !run.HasProposal {
			return types.ErrCareerNotFound
		}
		out = &types.CareerGenerationProposal{}
		if e = documentScope(tx, s).Where("run_id=?", id).Take(out).Error; e != nil {
			return structureNotFound(e)
		}
		canonical, e := material.parse(out.CanonicalJSON)
		if e != nil {
			return types.ErrCareerGenerationInvalid
		}
		if !reflect.DeepEqual(canonical, out.CanonicalJSON) {
			return types.ErrCareerGenerationInvalid
		}
		return nil
	})
	return
}
func (r *careerGenerationRepository) Cancel(ctx context.Context, id string, at time.Time) (out *types.CareerGenerationRun, err error) {
	now := extractionNow(at)
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var e error
		out, e = generationFind(tx, s, id)
		if e != nil {
			return e
		}
		if out.Status == "cancelled" {
			return nil
		}
		if types.CareerGenerationTerminal(out.Status) {
			return types.ErrCareerConflict
		}
		return generationTerminal(tx, out, types.CareerGenerationCancelled, "cancelled", now)
	})
	return
}
func (r *careerGenerationRepository) worker(ctx context.Context, id string, fn func(*gorm.DB, *types.CareerGenerationRun) error) error {
	if e := extractionWorkerContext(ctx); e != nil {
		return e
	}
	if !structureID(id) {
		return nil
	}
	db, e := (&careerExtractionRepository{r.db}).base(ctx)
	if e != nil {
		return e
	}
	var seed types.CareerGenerationRun
	if e = db.Select("id", "tenant_id", "subject_id").Where("id=?", id).Take(&seed).Error; e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if e := lockCareerSourceOwner(tx, generationScope(&seed)); e != nil {
			return e
		}
		run, e := generationFind(tx, generationScope(&seed), id)
		if errors.Is(e, types.ErrCareerNotFound) {
			return nil
		}
		if e != nil {
			return e
		}
		return fn(tx, run)
	})
}
func (r *careerGenerationRepository) Claim(ctx context.Context, id string, at time.Time) (out *types.CareerGenerationLease, err error) {
	now := extractionNow(at)
	err = r.worker(ctx, id, func(tx *gorm.DB, run *types.CareerGenerationRun) error {
		if e := generationExpire(tx, run, now); e != nil {
			return e
		}
		if run.Status != "queued" || run.SendConsumedAt != nil {
			return nil
		}
		s, b, _, code, e := generationLive(tx, run)
		if e != nil {
			return e
		}
		if code != "" {
			return generationTerminal(tx, run, "failed", code, now)
		}
		var raw *types.CareerStructureSource
		var base *types.CareerApprovedPreview
		if run.Operation == types.CareerGenerationRewrite {
			m, e := generationMaterialSource(tx.WithContext(generationSourceOwnerContext(tx.Statement.Context, run)), run, true, map[string]bool{})
			if e != nil {
				return e
			}
			raw, base = m.raw, m.base
		}
		run.Status = "running"
		run.StartedAt = &now
		run.DeadlineAt = now.Add(types.CareerGenerationTimeout)
		run.LeaseToken = uuid.NewString()
		if e = generationSave(tx, run); e != nil {
			return e
		}
		out = &types.CareerGenerationLease{Run: run, Sources: s, BoundaryReview: b, Token: run.LeaseToken, ResumeSource: raw, BaseApproved: base}
		return nil
	})
	return
}
func (r *careerGenerationRepository) ConsumeSend(ctx context.Context, id, token, model, payload string, at time.Time) (ok bool, err error) {
	now := extractionNow(at)
	err = r.worker(ctx, id, func(tx *gorm.DB, run *types.CareerGenerationRun) error {
		if e := generationExpire(tx, run, now); e != nil {
			return e
		}
		if run.Status != "running" || run.LeaseToken != token || token == "" || run.SendConsumedAt != nil {
			return nil
		}
		_, _, _, code, e := generationLive(tx, run)
		if e != nil {
			return e
		}
		if code != "" {
			return generationTerminal(tx, run, "failed", code, now)
		}
		if model != run.ModelDigest || payload != run.PayloadDigest {
			return generationTerminal(tx, run, "failed", "configuration_changed", now)
		}
		code, e = careerAdmitModelRequest(tx, generationScope(run), "composition", run.ID, run.ModelID, false)
		if e != nil {
			return e
		}
		if code != "" {
			return generationTerminal(tx, run, "failed", code, now)
		}
		run.SendConsumedAt = &now
		if e = generationSave(tx, run); e != nil {
			return e
		}
		ok = true
		return nil
	})
	return
}
func generationSafeCode(code string) bool {
	switch code {
	case "", "cancelled", "queue_timeout", "access_revoked", "source_changed", "configuration_changed", "model_unavailable", "model_failed", "invalid_model_output", "model_timeout", "model_canceled", "delivery_unknown", "capacity_limit":
		return true
	}
	return false
}
func (r *careerGenerationRepository) Complete(ctx context.Context, in types.CareerGenerationCompletion, at time.Time) (ok bool, err error) {
	if !generationSafeCode(in.SafeCode) || (in.Status != "succeeded" && in.Status != "failed" && in.Status != "unknown") {
		return false, types.ErrCareerGenerationInvalid
	}
	now := extractionNow(at)
	err = r.worker(ctx, in.RunID, func(tx *gorm.DB, run *types.CareerGenerationRun) error {
		if e := generationExpire(tx, run, now); e != nil {
			return e
		}
		if run.Status != "running" || run.LeaseToken != in.LeaseToken || in.LeaseToken == "" {
			return nil
		}
		_, _, _, code, e := generationLive(tx, run)
		if e != nil {
			return e
		}
		if code != "" {
			state := "failed"
			if run.SendConsumedAt != nil {
				state = "unknown"
			}
			return generationTerminal(tx, run, state, code, now)
		}
		if in.Status == "succeeded" {
			if run.SendConsumedAt == nil || len(in.ProposalJSON) == 0 || len(in.ProposalJSON) > types.CareerGenerationMaxProposalBytes {
				return types.ErrCareerGenerationInvalid
			}
			material, e := generationMaterialSource(tx.WithContext(generationSourceOwnerContext(tx.Statement.Context, run)), run, true, map[string]bool{})
			if e != nil {
				return e
			}
			canonical, e := material.parse(in.ProposalJSON)
			if e != nil {
				return types.ErrCareerGenerationInvalid
			}
			if e = generationPrivateTextCapacity(tx, generationScope(run), int64(len(canonical))); e != nil {
				if !errors.Is(e, types.ErrCareerGenerationLimit) {
					return e
				}
				return generationTerminal(tx, run, "unknown", "capacity_limit", now)
			}
			run.HasProposal = true
			if e = generationTerminal(tx, run, "succeeded", "", now); e != nil {
				return e
			}
			if e = tx.Create(&types.CareerGenerationProposal{RunID: run.ID, TenantID: run.TenantID, SubjectID: run.SubjectID, CompositionID: run.CompositionID, BoundaryRevision: run.BoundaryRevision, CanonicalJSON: canonical, ByteSize: int64(len(canonical)), CreatedAt: now}).Error; e != nil {
				return e
			}
		} else {
			if len(in.ProposalJSON) != 0 {
				return types.ErrCareerGenerationInvalid
			}
			state := in.Status
			code := in.SafeCode
			if run.SendConsumedAt != nil {
				state = "unknown"
				if code == "" {
					code = "delivery_unknown"
				}
			} else if state != "failed" {
				return types.ErrCareerGenerationInvalid
			}
			if e = generationTerminal(tx, run, state, code, now); e != nil {
				return e
			}
		}
		ok = true
		return nil
	})
	return
}
func (r *careerGenerationRepository) Reconcile(ctx context.Context, at time.Time, limit int) (out []*types.CareerGenerationRun, err error) {
	out = []*types.CareerGenerationRun{}
	if e := extractionWorkerContext(ctx); e != nil {
		return nil, e
	}
	if limit < 1 || limit > 500 {
		return nil, types.ErrCareerGenerationInvalid
	}
	db, e := (&careerExtractionRepository{r.db}).base(ctx)
	if e != nil {
		return nil, e
	}
	now := extractionNow(at)
	var rows []types.CareerGenerationRun
	if e = db.Select("id").Where("status IN ? AND (deadline_at<=? OR (status='queued' AND next_dispatch_at<=?))", []string{"queued", "running"}, now, now).Order("deadline_at,id").Limit(limit).Find(&rows).Error; e != nil {
		return nil, e
	}
	for _, v := range rows {
		if e = r.worker(ctx, v.ID, func(tx *gorm.DB, run *types.CareerGenerationRun) error {
			if e := generationExpire(tx, run, now); e != nil {
				return e
			}
			if run.Status != "queued" || run.SendConsumedAt != nil || run.NextDispatchAt.After(now) {
				return nil
			}
			_, _, _, code, e := generationLive(tx, run)
			if e != nil {
				return e
			}
			if code != "" {
				return generationTerminal(tx, run, "failed", code, now)
			}
			if run.Dispatches >= 20 {
				return generationTerminal(tx, run, "timed_out", "queue_timeout", now)
			}
			run.Dispatches++
			run.NextDispatchAt = now.Add(types.CareerGenerationDispatchInterval)
			if e = generationSave(tx, run); e != nil {
				return e
			}
			out = append(out, run)
			return nil
		}); e != nil {
			return nil, e
		}
	}
	return out, nil
}
