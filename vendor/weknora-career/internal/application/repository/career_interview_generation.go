package repository

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"time"
	"unicode"

	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	domain "github.com/Tencent/WeKnora/internal/infrastructure/careerinterview"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type careerInterviewGenerationRepository struct {
	db                  *gorm.DB
	projectionRecipient string
}

func NewCareerInterviewGenerationRepository(db *gorm.DB) interfaces.CareerInterviewGenerationRepository {
	return NewCareerInterviewGenerationRepositoryWithProjection(db, "")
}

func NewCareerInterviewGenerationRepositoryWithProjection(db *gorm.DB, recipient string) interfaces.CareerInterviewGenerationRepository {
	if !validExtractionDigest(recipient) {
		recipient = ""
	}
	return &careerInterviewGenerationRepository{db: db, projectionRecipient: recipient}
}

// Dialect capability only; schema presence and authorization are still checked
// transactionally by every real repository/helper operation.
func (r *careerInterviewGenerationRepository) MemoryContextAvailable() bool {
	return r != nil && r.db != nil && r.db.Dialector != nil && r.db.Dialector.Name() == "postgres"
}
func (r *careerInterviewGenerationRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	return (&careerInterviewRepository{r.db}).owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		return fn(tx.WithContext(interviewProjectionContext(tx.Statement.Context, r.projectionRecipient)), s)
	})
}
func igScope(r *types.CareerInterviewRunRecord) types.CareerScope {
	return types.CareerScope{TenantID: r.TenantID, SubjectID: r.SubjectID}
}
func igTerminal(s string) bool                   { return s != "queued" && s != "running" }
func igPublic(r *types.CareerInterviewRunRecord) { r.DeliveryMayHaveOccurred = r.SendConsumedAt != nil }
func igHash(in types.CareerInterviewInput) string {
	b, _ := json.Marshal(in)
	return structureDigest(string(b))
}
func igFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerInterviewRunRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var v types.CareerInterviewRunRecord
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&v).Error; e != nil {
		return nil, structureNotFound(e)
	}
	igPublic(&v)
	return &v, nil
}
func igIntent(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerInterviewIntentRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var v types.CareerInterviewIntentRecord
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&v).Error; e != nil {
		return nil, structureNotFound(e)
	}
	return &v, nil
}
func igSlot(tx *gorm.DB, s types.CareerScope, id string, create bool) (*types.CareerInterviewGenerationSlot, error) {
	if create {
		v := types.CareerInterviewGenerationSlot{TenantID: s.TenantID, SubjectID: s.SubjectID, SessionID: id}
		if e := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&v).Error; e != nil {
			return nil, e
		}
	}
	var v types.CareerInterviewGenerationSlot
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("session_id=?", id).Take(&v).Error; e != nil {
		return nil, structureNotFound(e)
	}
	return &v, nil
}
func igMember(tx *gorm.DB, s types.CareerScope, id uint64, member, user time.Time) error {
	m, e := extractionMember(tx, s)
	if e != nil {
		return e
	}
	if m.MembershipID != id || !m.MembershipUpdatedAt.Equal(member) || !m.UserUpdatedAt.Equal(user) {
		return types.ErrCareerForbidden
	}
	return nil
}
func igInput(tx *gorm.DB, s types.CareerScope, id string, rev int64, seq int, op string, current bool) (*types.CareerInterviewRecord, *domain.Prepared, error) {
	row, e := interviewFind(tx, s, id)
	if e != nil {
		return nil, nil, e
	}
	view, sources, e := interviewRead(tx, s, row)
	if e != nil {
		return nil, nil, e
	}
	if seq < 1 || seq > 41 || seq%2 != 1 || len(view.Messages) < seq-1 {
		return nil, nil, types.ErrCareerConflict
	}
	if current {
		if row.Revision != rev || row.NextSequence != seq || row.Status == "cancelled" {
			return nil, nil, types.ErrCareerConflict
		}
		if op == "review" {
			if row.Status != "ended" {
				return nil, nil, types.ErrCareerConflict
			}
		} else if row.Status != "draft" && row.Status != "active" {
			return nil, nil, types.ErrCareerConflict
		}
	}
	input := types.CareerInterviewInput{Operation: op, Mode: row.Mode, SessionRevision: rev, ExpectedNextSequence: seq, Sources: sources, Transcript: append([]types.CareerInterviewMessage{}, view.Messages[:seq-1]...), RubricVersion: types.CareerInterviewRubricVersion}
	p, e := domain.Prepare(input)
	if e != nil {
		return nil, nil, types.ErrCareerInterviewInvalid
	}
	return row, p, nil
}
func igSave(tx *gorm.DB, r *types.CareerInterviewRunRecord) error {
	igPublic(r)
	return tx.Save(r).Error
}
func igFinish(tx *gorm.DB, r *types.CareerInterviewRunRecord, status, code string, now time.Time) error {
	r.Status = status
	r.ErrorCode = code
	r.FinishedAt = &now
	r.LeaseToken = ""
	if r.SendConsumedAt != nil && status != "succeeded" {
		if e := documentScope(tx, igScope(r)).Model(&types.CareerInterviewGenerationSlot{}).Where("session_id=?", r.SessionID).Update("unresolved_delivery", true).Error; e != nil {
			return e
		}
	}
	return igSave(tx, r)
}
func igFence(tx *gorm.DB, r *types.CareerInterviewRunRecord, now time.Time) error {
	if r.ContextErasedAt != nil {
		return nil
	}
	if igTerminal(r.Status) {
		return nil
	}
	slot, e := igSlot(tx, igScope(r), r.SessionID, false)
	if e != nil {
		return e
	}
	live := slot.HeadRunID != nil && *slot.HeadRunID == r.ID && slot.Epoch == r.Epoch
	if live && r.DeadlineAt.After(now) {
		return nil
	}
	status, code := "timed_out", "deadline_exceeded"
	if !live {
		status, code = "failed", "stale_generation"
	}
	if r.SendConsumedAt != nil {
		status, code = "unknown", "delivery_unknown"
	}
	return igFinish(tx, r, status, code, now)
}
func igSource(tx *gorm.DB, r *types.CareerInterviewRunRecord, current bool) (*types.CareerInterviewRecord, *domain.Prepared, error) {
	if r.ContextErasedAt != nil {
		return nil, nil, types.ErrCareerContextDeleted
	}
	if e := igMember(tx, igScope(r), r.MembershipID, r.MembershipUpdatedAt, r.UserUpdatedAt); e != nil {
		return nil, nil, e
	}
	if current && r.Status == "running" && r.SendConsumedAt != nil {
		allowed, e := careerContinueModelRequest(tx, igScope(r), "interview", r.ID)
		if e != nil {
			return nil, nil, e
		}
		if !allowed {
			return nil, nil, types.ErrCareerConflict
		}
	}
	row, p, e := igInput(tx, igScope(r), r.SessionID, r.SessionRevision, r.ExpectedNextSequence, r.Operation, current)
	if e != nil {
		return nil, nil, e
	}
	frozen, e := careerLoadInterviewDisclosure(tx, igScope(r), r.IntentID)
	if e != nil {
		return nil, nil, e
	}
	if frozen != nil {
		if current {
			p, e = igCurrentDisclosure(tx, igScope(r), r.SessionID, p, frozen)
		} else {
			p, e = domain.Prepare(frozen.ModelInput)
		}
		if e != nil {
			return nil, nil, e
		}
	}
	if frozen != nil {
		if e = interviewProjectionPinsMatch(tx, igScope(r), "run", r.ID, frozen.ModelInput.MemoryContext); e != nil {
			return nil, nil, e
		}
	}
	if igHash(p.ModelInput()) != r.PayloadDigest {
		return nil, nil, types.ErrCareerConflict
	}
	return row, p, nil
}
func igIntentInput(tx *gorm.DB, s types.CareerScope, i *types.CareerInterviewIntentRecord, current bool) (*domain.Prepared, error) {
	if i.ContextErasedAt != nil {
		return nil, types.ErrCareerContextDeleted
	}
	if e := igMember(tx, s, i.MembershipID, i.MembershipUpdatedAt, i.UserUpdatedAt); e != nil {
		return nil, e
	}
	_, p, e := igInput(tx, s, i.SessionID, i.SessionRevision, i.ExpectedNextSequence, i.Operation, current)
	if e != nil {
		return nil, e
	}
	frozen, e := careerLoadInterviewDisclosure(tx, s, i.ID)
	if e != nil {
		return nil, e
	}
	if frozen != nil {
		if current {
			p, e = igCurrentDisclosure(tx, s, i.SessionID, p, frozen)
		} else {
			p, e = domain.Prepare(frozen.ModelInput)
		}
		if e != nil {
			return nil, e
		}
	}
	if igHash(p.ModelInput()) != i.PayloadDigest {
		return nil, types.ErrCareerConflict
	}
	return p, nil
}
func igView(i *types.CareerInterviewIntentRecord, p *domain.Prepared) *types.CareerInterviewIntentView {
	return &types.CareerInterviewIntentView{ID: i.ID, SessionID: i.SessionID, ModelID: i.ModelID, Provider: i.Provider, ModelName: i.ModelName, Destination: i.Destination, ModelInput: p.ModelInput(), PreviousRunID: i.PreviousRunID, ParentRunID: i.ParentRunID, DeliveryWarning: i.DeliveryWarning, CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt, Consumed: i.ConsumedAt != nil}
}
func igRecipient(in types.CareerInterviewIntentIssue) bool {
	for _, v := range []string{in.ModelID, in.Provider, in.ModelName, in.Destination} {
		if strings.TrimSpace(v) != v || strings.ContainsFunc(v, unicode.IsControl) {
			return false
		}
	}
	if !interviewText(in.ModelID, 256, false) || !interviewText(in.Provider, 200, false) || !interviewText(in.ModelName, 200, false) || !interviewText(in.Destination, 2000, false) || !validExtractionDigest(in.ModelDigest) || !validExtractionDigest(in.ProtocolDigest) {
		return false
	}
	u, e := url.Parse(in.Destination)
	return e == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.Opaque == ""
}
func (r *careerInterviewGenerationRepository) IssueIntent(ctx context.Context, in types.CareerInterviewIntentIssue) (out *types.CareerInterviewIntentView, err error) {
	if !r.MemoryContextAvailable() {
		return nil, types.ErrCareerMemoryContextUnavailable
	}
	if !structureID(in.SessionID) || in.ExpectedRevision < 1 || !igRecipient(in) {
		return nil, types.ErrCareerInterviewInvalid
	}
	now := extractionNow(in.Now)
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		session, e := interviewFind(tx, s, in.SessionID)
		if e != nil {
			return e
		}
		_, p, e := igInput(tx, s, in.SessionID, in.ExpectedRevision, session.NextSequence, in.Operation, true)
		if e != nil {
			return e
		}
		p, e = igContextPrepared(tx, s, in.SessionID, p, in.SelectedMemories)
		if e != nil {
			return e
		}
		protocol, e := careerinterviewmodel.ProtocolDigest(p.ModelInput())
		if e != nil {
			return types.ErrCareerInterviewInvalid
		}
		if p.ModelInput().MemoryContext == nil && protocol != in.ProtocolDigest {
			return types.ErrCareerConflict
		}
		if p.ModelInput().MemoryContext != nil {
			if e = careerCheckPublishedMemoryCycle(tx, s, in.SessionID, in.SelectedMemories); e != nil {
				return e
			}
		}
		slot, e := igSlot(tx, s, in.SessionID, true)
		if e != nil {
			return e
		}
		attempt := 1
		var parent *string
		if slot.HeadRunID != nil {
			head, e := igFind(tx, s, *slot.HeadRunID)
			if e != nil {
				return e
			}
			if e = igFence(tx, head, now); e != nil {
				return e
			}
			if !igTerminal(head.Status) {
				return types.ErrCareerConflict
			}
			same := head.SessionRevision == in.ExpectedRevision && head.ExpectedNextSequence == session.NextSequence && head.Operation == in.Operation
			if head.Status == "succeeded" && same {
				return types.ErrCareerConflict
			}
			if head.Status != "succeeded" {
				attempt = head.Attempt + 1
				if same && head.ContextErasedAt == nil {
					v := head.ID
					parent = &v
				}
			}
			slot, e = igSlot(tx, s, in.SessionID, false)
			if e != nil {
				return e
			}
		}
		if attempt > types.CareerInterviewGenerationMaxAttempts {
			return types.ErrCareerInterviewLimit
		}
		// Review success cannot be hidden by a later unrelated history record.
		if in.Operation == "review" {
			var n int64
			if e = documentScope(tx, s).Model(&types.CareerInterviewGenerationOutput{}).Where("session_id=? AND session_revision=? AND review IS NOT NULL", session.ID, session.Revision).Count(&n).Error; e != nil {
				return e
			}
			if n > 0 {
				return types.ErrCareerConflict
			}
		}
		if e = documentScope(tx, s).Where("consumed_at IS NULL AND context_erased_at IS NULL AND expires_at<=?", now).Delete(&types.CareerInterviewIntentRecord{}).Error; e != nil {
			return e
		}
		var n int64
		if e = documentScope(tx, s).Model(&types.CareerInterviewIntentRecord{}).Count(&n).Error; e != nil {
			return e
		}
		if n >= types.CareerInterviewGenerationMaxIntents {
			return types.ErrCareerInterviewLimit
		}
		m, e := extractionMember(tx, s)
		if e != nil {
			return e
		}
		now, e = interviewContextClock(tx, p.ModelInput().MemoryContext, now)
		if e != nil {
			return e
		}
		expires, _ := interviewContextDeadline(p.ModelInput().MemoryContext, now.Add(types.CareerInterviewIntentTTL))
		if !expires.After(now) {
			return types.ErrCareerMemoryContextChanged
		}
		i := &types.CareerInterviewIntentRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, SessionID: session.ID, SessionRevision: session.Revision, ExpectedNextSequence: session.NextSequence, Operation: in.Operation, ModelID: in.ModelID, ModelDigest: in.ModelDigest, ProtocolDigest: protocol, PayloadDigest: igHash(p.ModelInput()), Provider: in.Provider, ModelName: in.ModelName, Destination: in.Destination, Epoch: slot.Epoch, PreviousRunID: slot.HeadRunID, ParentRunID: parent, DeliveryWarning: slot.UnresolvedDelivery, Attempt: attempt, MembershipID: m.MembershipID, MembershipUpdatedAt: m.MembershipUpdatedAt, UserUpdatedAt: m.UserUpdatedAt, CreatedAt: now, ExpiresAt: expires}
		if e = tx.Create(i).Error; e != nil {
			return e
		}
		out = igView(i, p)
		if p.ModelInput().MemoryContext != nil {
			disclosure, e := careerinterviewmodel.BuildDisclosure(p, now)
			if e != nil {
				return types.ErrCareerInterviewInvalid
			}
			if e = careerStoreInterviewDisclosure(tx, s, i.ID, i.SessionID, *disclosure); e != nil {
				return e
			}
			out.Disclosure = disclosure
		}
		return nil
	})
	return
}
func (r *careerInterviewGenerationRepository) GetIntent(ctx context.Context, id string) (out *types.CareerInterviewIntentView, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		i, e := igIntent(tx, s, id)
		if e != nil {
			return e
		}
		if i.ContextErasedAt != nil {
			return types.ErrCareerContextDeleted
		}
		frozen, e := careerLoadInterviewDisclosure(tx, s, i.ID)
		if e != nil {
			return e
		}
		if i.ConsumedAt != nil && frozen != nil {
			if !igFrozenMatches(i, frozen) {
				return types.ErrCareerConflict
			}
			out = igFrozenIntentView(i, frozen)
			return nil
		}
		if i.ConsumedAt == nil && !i.ExpiresAt.After(extractionNow(time.Time{})) {
			return types.ErrCareerConflict
		}
		p, e := igIntentInput(tx, s, i, i.ConsumedAt == nil)
		if e != nil {
			return e
		}
		out = igView(i, p)
		out.Disclosure = frozen
		return nil
	})
	return
}
func (r *careerInterviewGenerationRepository) ConfirmIntent(ctx context.Context, in types.CareerInterviewIntentConfirm) (out *types.CareerInterviewRunRecord, err error) {
	if !in.Approved || !structureID(in.IntentID) || !validExtractionDigest(in.RequestKey) {
		return nil, types.ErrCareerInterviewInvalid
	}
	now := extractionNow(in.Now)
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var receipt types.CareerInterviewGenerationReceipt
		e := documentScope(tx, s).Where("request_key=?", in.RequestKey).Take(&receipt).Error
		if e == nil {
			if receipt.IntentID == nil || receipt.RunID == nil {
				return types.ErrCareerNotFound
			}
			if *receipt.IntentID != in.IntentID {
				return types.ErrCareerConflict
			}
			run, e := igFind(tx, s, *receipt.RunID)
			if e != nil {
				return e
			}
			if e = igReadRunAccess(tx, run); e != nil {
				return e
			}
			out = run
			return nil
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		i, e := igIntent(tx, s, in.IntentID)
		if e != nil {
			return e
		}
		if i.ContextErasedAt != nil {
			return types.ErrCareerContextDeleted
		}
		// Receipt miss cannot turn an already-consumed intent into a new send,
		// regardless of whether a disabled model selector supplied digests.
		if i.ConsumedAt != nil {
			return types.ErrCareerConflict
		}
		if !validExtractionDigest(in.CurrentModelDigest) || !validExtractionDigest(in.CurrentProtocolDigest) {
			return types.ErrCareerInterviewInvalid
		}
		if i.ModelDigest != in.CurrentModelDigest || i.ProtocolDigest != in.CurrentProtocolDigest {
			return types.ErrCareerConflict
		}
		prepared, e := igIntentInput(tx, s, i, true)
		if e != nil {
			return e
		}
		now, e = interviewContextClock(tx, prepared.ModelInput().MemoryContext, now)
		if e != nil {
			return e
		}
		if !i.ExpiresAt.After(now) {
			return types.ErrCareerConflict
		}
		slot, e := igSlot(tx, s, i.SessionID, false)
		if e != nil {
			return e
		}
		if slot.Epoch != i.Epoch || !reflect.DeepEqual(slot.HeadRunID, i.PreviousRunID) || slot.UnresolvedDelivery != i.DeliveryWarning {
			return types.ErrCareerConflict
		}
		if slot.HeadRunID != nil {
			head, e := igFind(tx, s, *slot.HeadRunID)
			if e != nil {
				return e
			}
			if !igTerminal(head.Status) {
				return types.ErrCareerConflict
			}
		}
		for _, count := range []struct {
			model any
			cap   int64
		}{{&types.CareerInterviewRunRecord{}, types.CareerInterviewGenerationMaxRuns}, {&types.CareerInterviewGenerationReceipt{}, types.CareerInterviewMaxReceipts}} {
			var n int64
			if e = documentScope(tx, s).Model(count.model).Count(&n).Error; e != nil {
				return e
			}
			if n >= count.cap {
				return types.ErrCareerInterviewLimit
			}
		}
		deadline, recall := interviewContextDeadline(prepared.ModelInput().MemoryContext, now.Add(types.CareerInterviewIntentTTL))
		if recall {
			deadline, _ = interviewContextDeadline(prepared.ModelInput().MemoryContext, now.Add(types.CareerInterviewRunTimeout))
		}
		if !deadline.After(now) {
			return types.ErrCareerMemoryContextChanged
		}
		run := &types.CareerInterviewRunRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, IntentID: i.ID, SessionID: i.SessionID, SessionRevision: i.SessionRevision, ExpectedNextSequence: i.ExpectedNextSequence, Operation: i.Operation, Status: "queued", ModelID: i.ModelID, ModelDigest: i.ModelDigest, ProtocolDigest: i.ProtocolDigest, PayloadDigest: i.PayloadDigest, Epoch: i.Epoch + 1, PreviousRunID: i.PreviousRunID, ParentRunID: i.ParentRunID, DeliveryWarning: i.DeliveryWarning, Attempt: i.Attempt, MembershipID: i.MembershipID, MembershipUpdatedAt: i.MembershipUpdatedAt, UserUpdatedAt: i.UserUpdatedAt, CreatedAt: now, DeadlineAt: deadline}
		if e = tx.Create(run).Error; e != nil {
			return e
		}
		if e = careerAttachInterviewRunContext(tx, s, i.ID, run.ID); e != nil {
			return e
		}
		slot.Epoch = run.Epoch
		slot.HeadRunID = &run.ID
		if e = tx.Save(slot).Error; e != nil {
			return e
		}
		i.ConsumedAt = &now
		i.RequestKey = &in.RequestKey
		i.RunID = &run.ID
		if e = tx.Save(i).Error; e != nil {
			return e
		}
		receipt = types.CareerInterviewGenerationReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, IntentID: &i.ID, RunID: &run.ID, SessionID: &run.SessionID}
		if e = tx.Create(&receipt).Error; e != nil {
			return e
		}
		out = run
		return nil
	})
	return
}
func (r *careerInterviewGenerationRepository) GetRun(ctx context.Context, id string) (out *types.CareerInterviewRunRecord, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		v, e := igFind(tx, s, id)
		if e != nil {
			return e
		}
		if e = igReadRunAccess(tx, v); e != nil {
			return e
		}
		out = v
		return nil
	})
	return
}

// GetRunByIntent exposes only the already-created run, without opening the
// confirmation path or returning an intent's private disclosure.
func (r *careerInterviewGenerationRepository) GetRunByIntent(ctx context.Context, sessionID, intentID string) (out *types.CareerInterviewRunRecord, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if !structureID(sessionID) || !structureID(intentID) {
			return types.ErrCareerNotFound
		}
		var run types.CareerInterviewRunRecord
		if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&run, "session_id=? AND intent_id=?", sessionID, intentID).Error; e != nil {
			return structureNotFound(e)
		}
		if e := igReadRunAccess(tx, &run); e != nil {
			return e
		}
		igPublic(&run)
		out = &run
		return nil
	})
	return
}
func (r *careerInterviewGenerationRepository) ListRuns(ctx context.Context, id string, limit, offset int) (out []types.CareerInterviewRunRecord, total int64, err error) {
	out = []types.CareerInterviewRunRecord{}
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, 0, types.ErrCareerInterviewInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := interviewFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, _, e = interviewRead(tx, s, row); e != nil {
			return e
		}
		q := documentScope(tx, s).Model(&types.CareerInterviewRunRecord{}).Where("session_id=? AND context_erased_at IS NULL", id)
		if e = q.Count(&total).Error; e != nil {
			return e
		}
		if e = q.Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&out).Error; e != nil {
			return e
		}
		for i := range out {
			if e = igReadRunAccess(tx, &out[i]); e != nil {
				return e
			}
			igPublic(&out[i])
		}
		return nil
	})
	return
}
func (r *careerInterviewGenerationRepository) Output(ctx context.Context, id string) (out *types.CareerInterviewGenerationOutput, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		run, e := igFind(tx, s, id)
		if e != nil {
			return e
		}
		if e = igReadRunAccess(tx, run); e != nil {
			return e
		}
		if run.Status != "succeeded" {
			return types.ErrCareerConflict
		}
		var v types.CareerInterviewGenerationOutput
		if e = documentScope(tx, s).Where("run_id=?", id).Take(&v).Error; e != nil {
			return structureNotFound(e)
		}
		out = &v
		return nil
	})
	return
}
func (r *careerInterviewGenerationRepository) CancelRun(ctx context.Context, id string, at time.Time) (out *types.CareerInterviewRunRecord, err error) {
	now := extractionNow(at)
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		run, e := igFind(tx, s, id)
		if e != nil {
			return e
		}
		if e = igReadRunAccess(tx, run); e != nil {
			return e
		}
		if !igTerminal(run.Status) {
			if e = igFinish(tx, run, "cancelled", "user_cancelled", now); e != nil {
				return e
			}
		}
		out = run
		return nil
	})
	return
}
