package repository

import (
	"bytes"
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func answerBinding(row *types.CareerAnswerRecord) types.CareerAnswerBinding {
	b := types.CareerAnswerBinding{IntentID: row.ID, RunID: row.ID, PayloadDigest: row.PayloadDigest, EvidenceDigest: row.EvidenceDigest, ProtocolDigest: row.ProtocolDigest, ModelDigest: row.ModelDigest}
	if row.LeaseToken != nil {
		b.LeaseToken = *row.LeaseToken
	}
	if row.DeadlineAt != nil {
		b.DeadlineAt = *row.DeadlineAt
	}
	return b
}
func answerBound(row *types.CareerAnswerRecord, b types.CareerAnswerBinding) bool {
	current := answerBinding(row)
	return current.IntentID == b.IntentID && current.RunID == b.RunID && current.LeaseToken == b.LeaseToken && current.PayloadDigest == b.PayloadDigest && current.EvidenceDigest == b.EvidenceDigest && current.ProtocolDigest == b.ProtocolDigest && current.ModelDigest == b.ModelDigest && current.DeadlineAt.Equal(b.DeadlineAt)
}
func answerContinue(tx *gorm.DB, s types.CareerScope, row *types.CareerAnswerRecord, b types.CareerAnswerBinding) error {
	now, e := careerPreferenceTime(tx, time.Time{})
	if e != nil {
		return e
	}
	if row.Status != "sending" || !answerBound(row, b) || row.DeadlineAt == nil || !now.Before(*row.DeadlineAt) {
		return types.ErrCareerConflict
	}
	if e = answerCredential(tx, s, row); e != nil {
		return e
	}
	if _, _, e = answerPrepared(tx, s, row, true); e != nil {
		return e
	}
	allowed, e := careerContinueModelRequest(tx, s, "answer", row.ID)
	if e != nil {
		return e
	}
	if !allowed {
		return types.ErrCareerConflict
	}
	var unchanged bool
	e = tx.Raw(`SELECT EXISTS(SELECT 1 FROM career_model_request_reservations r JOIN career_preferences p ON p.tenant_id=r.tenant_id AND p.subject_id=r.subject_id WHERE r.tenant_id=? AND r.subject_id=? AND r.operation='answer' AND r.run_id=? AND r.preferences_revision=p.revision)`, s.TenantID, s.SubjectID, row.ID).Scan(&unchanged).Error
	if e != nil {
		return e
	}
	if !unchanged {
		return types.ErrCareerConflict
	}
	return nil
}
func (r *careerAnswerRepository) Consume(ctx context.Context, id, digest, key string) (*types.CareerAnswerDispatch, error) {
	if !validExtractionDigest(digest) || !validExtractionDigest(key) {
		return nil, types.ErrCareerNativeInvalid
	}
	var out *types.CareerAnswerDispatch
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := answerFind(tx, s, id)
		if e != nil {
			return e
		}
		if e = answerExpire(tx, row); e != nil {
			return e
		}
		if row.Status != "awaiting_consent" {
			v, e := answerView(tx, s, row)
			if e != nil {
				return e
			}
			out = &types.CareerAnswerDispatch{View: v, Replayed: true}
			return nil
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		if digest != row.ModelDigest || !now.Before(row.ExpiresAt) {
			return types.ErrCareerConflict
		}
		if e = answerCredential(tx, s, row); e != nil {
			return e
		}
		if _, _, e = answerPrepared(tx, s, row, true); e != nil {
			return e
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerAnswerReceipt{}).Where("request_key=?", key).Count(&count).Error; e != nil {
			return e
		}
		if count != 0 {
			return types.ErrCareerConflict
		}
		if e = documentScope(tx, s).Model(&types.CareerAnswerReceipt{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= 10000 {
			return types.ErrCareerNativeLimit
		}
		if e = documentScope(tx, s).Model(&types.CareerAnswerRecord{}).Where("status='sending' AND deadline_at>?", now).Count(&count).Error; e != nil {
			return e
		}
		if count >= 2 {
			return types.ErrCareerNativeLimit
		}
		reason, e := careerAdmitModelRequest(tx, s, "answer", row.ID, row.ModelID, false)
		if e != nil {
			return e
		}
		if reason != "" {
			return types.ErrCareerConflict
		}
		receipt := types.CareerAnswerReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: key, AnswerID: &row.ID}
		if e = tx.Create(&receipt).Error; e != nil {
			return e
		}
		lease, deadline := uuid.NewString(), now.Add(90*time.Second)
		if e = tx.Model(row).Updates(map[string]any{"status": "sending", "send_consumed_at": now, "deadline_at": deadline, "lease_token": lease, "request_key": key}).Error; e != nil {
			return e
		}
		row.Status = "sending"
		row.SendConsumedAt = &now
		row.DeadlineAt = &deadline
		row.LeaseToken = &lease
		row.RequestKey = &key
		v, e := answerView(tx, s, row)
		if e != nil {
			return e
		}
		out = &types.CareerAnswerDispatch{View: v, Binding: answerBinding(row)}
		return nil
	})
	return out, e
}
func (r *careerAnswerRepository) Continue(ctx context.Context, b types.CareerAnswerBinding) error {
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := answerFind(tx, s, b.RunID)
		if e != nil {
			return e
		}
		return answerContinue(tx, s, row, b)
	})
}
func (r *careerAnswerRepository) Complete(ctx context.Context, b types.CareerAnswerBinding, raw []byte, usage *types.CareerAnswerTokenCounts) error {
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := answerFind(tx, s, b.RunID)
		if e != nil {
			return e
		}
		if row.Status == "succeeded" && answerBound(row, b) && bytes.Equal(row.OutputJSON, raw) {
			_, e := answerView(tx, s, row)
			return e
		}
		if e = answerContinue(tx, s, row, b); e != nil {
			return e
		}
		p, _, e := answerPrepared(tx, s, row, true)
		if e != nil {
			return e
		}
		if _, e = p.Parse(raw); e != nil {
			return types.ErrCareerNativeInvalid
		}
		if e = answerSize(tx, s, len(raw)); e != nil {
			return e
		}
		if e = tx.Model(row).Updates(map[string]any{"status": "succeeded", "output_json": raw, "completed_at": gorm.Expr("clock_timestamp()")}).Error; e != nil {
			return e
		}
		row.Status = "succeeded"
		if e = saveAnswerTokenUsage(tx, s, row, usage); e != nil {
			return e
		}
		row.OutputJSON = append([]byte(nil), raw...)
		_, e = answerView(tx, s, row)
		return e
	})
}

// FailInvalidOutput commits only the rejection and its numeric provider
// observation while the same consent and lease are still valid.
func (r *careerAnswerRepository) FailInvalidOutput(ctx context.Context, b types.CareerAnswerBinding, usage *types.CareerAnswerTokenCounts) error {
	if usage == nil || !usage.Valid() {
		return types.ErrCareerNativeInvalid
	}
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, err := answerFind(tx, s, b.RunID)
		if err != nil {
			return err
		}
		if row.Status == "unknown" && row.ErrorCode == "invalid_output" && answerBound(row, b) {
			return nil
		}
		if err = answerContinue(tx, s, row, b); err != nil {
			return err
		}
		if err = answerUnknown(tx, row, "invalid_output"); err != nil {
			return err
		}
		return saveAnswerTokenUsage(tx, s, row, usage)
	})
}

func (r *careerAnswerRepository) Fail(ctx context.Context, id, code string) error {
	if code != "provider_failed" && code != "cancelled" && code != "configuration_changed" && code != "invalid_output" {
		return types.ErrCareerNativeInvalid
	}
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := answerFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, _, e = answerPrepared(tx, s, row, false); e != nil {
			return e
		}
		return answerUnknown(tx, row, code)
	})
}
func (r *careerAnswerRepository) Cancel(ctx context.Context, id string) (*types.CareerAnswerView, error) {
	var out *types.CareerAnswerView
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := answerFind(tx, s, id)
		if e != nil {
			return e
		}
		if e = answerExpire(tx, row); e != nil {
			return e
		}
		if row.Status != "awaiting_consent" && row.Status != "sending" && row.Status != "cancelled" {
			return types.ErrCareerConflict
		}
		if row.Status != "cancelled" {
			if e = tx.Model(row).Updates(map[string]any{"status": "cancelled", "error_code": "cancelled", "completed_at": gorm.Expr("clock_timestamp()")}).Error; e != nil {
				return e
			}
			row.Status = "cancelled"
			row.ErrorCode = "cancelled"
		}
		out, e = answerView(tx, s, row)
		return e
	})
	return out, e
}
func (r *careerAnswerRepository) Delete(ctx context.Context, id string) error {
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := answerFind(tx, s, id)
		if e != nil {
			return e
		}
		if row.RetrievalMode == "evaluation" {
			return types.ErrCareerConflict
		}
		return tx.Delete(row).Error
	})
}
