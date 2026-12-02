package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func igBinding(r *types.CareerInterviewRunRecord) types.CareerInterviewSendBinding {
	return types.CareerInterviewSendBinding{IntentID: r.IntentID, RunID: r.ID, SessionID: r.SessionID, SessionRevision: r.SessionRevision, ExpectedNextSequence: r.ExpectedNextSequence, Operation: r.Operation, ModelDigest: r.ModelDigest, ProtocolDigest: r.ProtocolDigest, PayloadDigest: r.PayloadDigest, LeaseToken: r.LeaseToken, DeadlineAt: r.DeadlineAt}
}
func igBindingMatches(r *types.CareerInterviewRunRecord, b types.CareerInterviewSendBinding) bool {
	return b.IntentID == r.IntentID && b.RunID == r.ID && b.SessionID == r.SessionID && b.SessionRevision == r.SessionRevision && b.ExpectedNextSequence == r.ExpectedNextSequence && b.Operation == r.Operation && b.ModelDigest == r.ModelDigest && b.ProtocolDigest == r.ProtocolDigest && b.PayloadDigest == r.PayloadDigest && b.LeaseToken != "" && b.LeaseToken == r.LeaseToken && b.DeadlineAt.Equal(r.DeadlineAt)
}
func (r *careerInterviewGenerationRepository) worker(ctx context.Context, id string, fn func(*gorm.DB, *types.CareerInterviewRunRecord) error) error {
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
	var seed types.CareerInterviewRunRecord
	if e = db.Select("id", "tenant_id", "subject_id").Where("id=?", id).Take(&seed).Error; e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if e := lockCareerSourceOwner(tx, igScope(&seed)); e != nil {
			return e
		}
		run, e := igFind(tx, igScope(&seed), id)
		if errors.Is(e, types.ErrCareerNotFound) {
			return nil
		}
		if e != nil {
			return e
		}
		if run.ContextErasedAt != nil {
			return nil
		} // irreversible bone: no fence/hash/Prepare
		// Derived only from the owner-locked persistent run, never caller/queue owner.
		user := strings.TrimPrefix(run.SubjectID, "web_user:")
		if user == "" || user == run.SubjectID {
			return types.ErrCareerForbidden
		}
		ownerCtx := types.WithPrincipal(context.WithValue(tx.Statement.Context, types.TenantIDContextKey, run.TenantID), types.Principal{Type: types.PrincipalWebUser, ID: user, ActingVia: "career-interview-generation:" + run.ID})
		return fn(tx.WithContext(interviewProjectionContext(ownerCtx, r.projectionRecipient)), run)
	})
}
func igInvalidated(tx *gorm.DB, run *types.CareerInterviewRunRecord, e error, now time.Time) (bool, error) {
	if e == nil {
		return false, nil
	}
	if errors.Is(e, types.ErrCareerForbidden) || errors.Is(e, types.ErrCareerNotFound) || errors.Is(e, types.ErrCareerConflict) || errors.Is(e, types.ErrCareerInterviewInvalid) || errors.Is(e, types.ErrCareerInterviewLimit) || errors.Is(e, types.ErrCareerMemoryContextChanged) || errors.Is(e, types.ErrCareerMemoryDependencyCycle) || errors.Is(e, types.ErrCareerMemoryContextLimit) {
		status, code := "failed", "source_or_access_changed"
		if run.SendConsumedAt != nil {
			status, code = "unknown", "delivery_unknown"
		}
		return true, igFinish(tx, run, status, code, now)
	}
	return false, e
}
func (r *careerInterviewGenerationRepository) Claim(ctx context.Context, id string, at time.Time) (out *types.CareerInterviewGenerationLease, err error) {
	now := extractionNow(at)
	err = r.worker(ctx, id, func(tx *gorm.DB, run *types.CareerInterviewRunRecord) error {
		if e := igFence(tx, run, now); e != nil {
			return e
		}
		if run.Status != "queued" || run.SendConsumedAt != nil {
			return nil
		}
		_, p, e := igSource(tx, run, true)
		if stopped, se := igInvalidated(tx, run, e, now); stopped || se != nil {
			return se
		}
		run.Status = "running"
		run.LeaseToken = uuid.NewString()
		now, e = interviewContextClock(tx, p.ModelInput().MemoryContext, now)
		if e != nil {
			return e
		}
		run.DeadlineAt, _ = interviewContextDeadline(p.ModelInput().MemoryContext, now.Add(types.CareerInterviewRunTimeout))
		if !run.DeadlineAt.After(now) {
			return igFinish(tx, run, "failed", "source_or_access_changed", now)
		}
		if e = igSave(tx, run); e != nil {
			return e
		}
		out = &types.CareerInterviewGenerationLease{Run: *run, Input: p.ModelInput(), Binding: igBinding(run)}
		return nil
	})
	return
}
func (r *careerInterviewGenerationRepository) ConsumeSend(ctx context.Context, b types.CareerInterviewSendBinding, at time.Time) (ok bool, err error) {
	now := extractionNow(at)
	err = r.worker(ctx, b.RunID, func(tx *gorm.DB, run *types.CareerInterviewRunRecord) error {
		if e := igFence(tx, run, now); e != nil {
			return e
		}
		if run.Status != "running" || run.SendConsumedAt != nil || !igBindingMatches(run, b) {
			return nil
		}
		_, prepared, e := igSource(tx, run, true)
		if stopped, se := igInvalidated(tx, run, e, now); stopped || se != nil {
			return se
		}
		memory := prepared.ModelInput().MemoryContext
		now, e = interviewContextClock(tx, memory, now)
		if e != nil {
			return e
		}
		if !run.DeadlineAt.After(now) {
			return igFinish(tx, run, "timed_out", "deadline_exceeded", now)
		}
		usesMemory := memory != nil && (len(memory.Selected) > 0 || len(memory.Historical) > 0)
		code, e := careerAdmitModelRequest(tx, igScope(run), "interview", run.ID, run.ModelID, usesMemory)
		if e != nil {
			return e
		}
		if code != "" {
			return igFinish(tx, run, "failed", code, now)
		}
		run.SendConsumedAt = &now
		if e = igSave(tx, run); e != nil {
			return e
		}
		ok = true
		return nil
	})
	return
}
func (r *careerInterviewGenerationRepository) ContinueSend(ctx context.Context, b types.CareerInterviewSendBinding, at time.Time) (ok bool, err error) {
	now := extractionNow(at)
	err = r.worker(ctx, b.RunID, func(tx *gorm.DB, run *types.CareerInterviewRunRecord) error {
		if e := igFence(tx, run, now); e != nil {
			return e
		}
		if run.Status != "running" || run.SendConsumedAt == nil || !igBindingMatches(run, b) {
			return nil
		}
		_, prepared, e := igSource(tx, run, true)
		if stopped, se := igInvalidated(tx, run, e, now); stopped || se != nil {
			return se
		}
		now, e = interviewContextClock(tx, prepared.ModelInput().MemoryContext, now)
		if e != nil {
			return e
		}
		if e = igFence(tx, run, now); e != nil {
			return e
		}
		if run.Status != "running" {
			return nil
		}
		ok = true
		return nil
	})
	return
}
func (r *careerInterviewGenerationRepository) Complete(ctx context.Context, in types.CareerInterviewGenerationComplete, at time.Time) (ok bool, err error) {
	now := extractionNow(at)
	err = r.worker(ctx, in.Binding.RunID, func(tx *gorm.DB, run *types.CareerInterviewRunRecord) error {
		if e := igFence(tx, run, now); e != nil {
			return e
		}
		if run.Status != "running" || !igBindingMatches(run, in.Binding) {
			return nil
		}
		session, p, e := igSource(tx, run, true)
		if stopped, se := igInvalidated(tx, run, e, now); stopped || se != nil {
			return se
		}
		now, e = interviewContextClock(tx, p.ModelInput().MemoryContext, now)
		if e != nil {
			return e
		}
		if e = igFence(tx, run, now); e != nil {
			return e
		}
		if run.Status != "running" {
			return nil
		}
		if in.FailureCode != "" {
			// No provider error text is persisted. Once consumed, even a failure cannot prove non-delivery.
			if run.SendConsumedAt != nil {
				return igFinish(tx, run, "unknown", "delivery_unknown", now)
			}
			switch in.FailureCode {
			case "model_unavailable", "configuration_changed", "invalid_input", "cancelled":
				return igFinish(tx, run, "failed", in.FailureCode, now)
			default:
				return types.ErrCareerInterviewInvalid
			}

		}
		if run.SendConsumedAt == nil {
			return nil
		}
		memoryContext := p.ModelInput().MemoryContext
		if memoryContext != nil {
			e = careerCheckPublishedMemoryCycle(tx, igScope(run), run.SessionID, igMemorySelections(memoryContext))
			if stopped, se := igInvalidated(tx, run, e, now); stopped || se != nil {
				return se
			}
		}
		// All published private text and lineage either commit together, or are
		// rolled back before recording a safe post-send failure. No partial output.
		if e = tx.SavePoint("career_interview_publish").Error; e != nil {
			return e
		}
		output := types.CareerInterviewGenerationOutput{RunID: run.ID, TenantID: run.TenantID, SubjectID: run.SubjectID, SessionID: run.SessionID, SessionRevision: run.SessionRevision, CreatedAt: now}
		if run.Operation == types.CareerInterviewReviewOperation {
			review, e := p.ParseReview(in.RawOutput)
			if e != nil {
				return igFinish(tx, run, "failed", "invalid_model_output", now)
			}
			output.Review = review
		} else {
			question, e := p.ParseQuestion(in.RawOutput)
			if e != nil {
				return igFinish(tx, run, "failed", "invalid_model_output", now)
			}
			message := types.CareerInterviewMessageRecord{ID: uuid.NewString(), TenantID: run.TenantID, SubjectID: run.SubjectID, SessionID: run.SessionID, Sequence: run.ExpectedNextSequence, Role: "assistant", Kind: "question", Text: question.Text, CreatedAt: now}
			// A individually valid question can push the full escaped transcript
			// over the shared storage/read limit. Refuse before any append/CAS.
			input := p.ModelInput()
			prospective := *session
			prospective.Revision++
			prospective.NextSequence++
			prospectiveMessages := append(input.Transcript, types.CareerInterviewMessage{ID: message.ID, Sequence: message.Sequence, Role: message.Role, Kind: message.Kind, Text: message.Text})
			if e = interviewPayloadSize(&prospective, input.Sources, prospectiveMessages); e != nil {
				return igFinish(tx, run, "failed", "output_too_large", now)
			}
			if e = tx.Create(&message).Error; e != nil {
				return e
			}
			updated := documentScope(tx, igScope(run)).Model(&types.CareerInterviewRecord{}).Where("id=? AND revision=? AND next_sequence=?", session.ID, session.Revision, session.NextSequence).Updates(map[string]any{"status": "active", "revision": session.Revision + 1, "next_sequence": session.NextSequence + 1, "updated_at": now})
			if updated.Error != nil {
				return updated.Error
			}
			if updated.RowsAffected != 1 {
				return types.ErrCareerConflict
			}
			output.MessageID = &message.ID
			output.Question = question
		}
		if e = tx.Create(&output).Error; e != nil {
			return e
		}
		if memoryContext != nil {
			if e = careerPublishInterviewMemoryLineage(tx, igScope(run), run.ID, run.SessionID, output.MessageID); e != nil {
				if re := tx.RollbackTo("career_interview_publish").Error; re != nil {
					return re
				}
				if stopped, se := igInvalidated(tx, run, e, now); stopped || se != nil {
					return se
				}
				return e
			}
		}
		if e = igFinish(tx, run, "succeeded", "", now); e != nil {
			return e
		}
		ok = true
		return nil
	})
	return
}
func (r *careerInterviewGenerationRepository) Reconcile(ctx context.Context, at time.Time, limit int) (out []types.CareerInterviewRunRecord, err error) {
	if e := extractionWorkerContext(ctx); e != nil {
		return nil, e
	}
	if limit < 1 || limit > 100 {
		return nil, types.ErrCareerInterviewInvalid
	}
	now := extractionNow(at)
	db, e := (&careerExtractionRepository{r.db}).base(ctx)
	if e != nil {
		return nil, e
	}
	var seeds []types.CareerInterviewRunRecord
	if e = db.Select("id").Where("context_erased_at IS NULL AND status IN ?", []string{"queued", "running"}).Order("created_at ASC,id ASC").Limit(limit).Find(&seeds).Error; e != nil {
		return nil, e
	}
	out = []types.CareerInterviewRunRecord{}
	for _, seed := range seeds {
		if e = r.worker(ctx, seed.ID, func(tx *gorm.DB, run *types.CareerInterviewRunRecord) error {
			if e := igFence(tx, run, now); e != nil {
				return e
			}
			if igTerminal(run.Status) {
				return nil
			}
			_, _, e := igSource(tx, run, true)
			if stopped, se := igInvalidated(tx, run, e, now); stopped || se != nil {
				return se
			}
			if run.Status == "queued" && run.SendConsumedAt == nil {
				out = append(out, *run)
			}
			return nil
		}); e != nil {
			return nil, e
		}
	}
	return out, nil
}
